package contacts

import (
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/73ai/openbotkit/store"
)

func syncFromGmail(contactsDB, gmailDB *store.DB) (*SyncResult, error) {
	result := &SyncResult{}

	rows, err := gmailDB.Query(`
		SELECT addr, SUM(cnt) as total, MAX(last_date) as last_date FROM (
			SELECT from_addr as addr, COUNT(*) as cnt, MAX(date) as last_date FROM emails WHERE from_addr != '' GROUP BY from_addr
			UNION ALL
			SELECT to_addr as addr, COUNT(*) as cnt, MAX(date) as last_date FROM emails WHERE to_addr != '' GROUP BY to_addr
		) GROUP BY addr`)
	if err != nil {
		return nil, fmt.Errorf("query gmail addresses: %w", err)
	}
	defer rows.Close()

	type gmailAddr struct {
		raw       string
		count     int
		lastAtRaw sql.NullString
	}
	var addrs []gmailAddr
	for rows.Next() {
		var a gmailAddr
		if err := rows.Scan(&a.raw, &a.count, &a.lastAtRaw); err != nil {
			return nil, fmt.Errorf("scan gmail addr: %w", err)
		}
		addrs = append(addrs, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	type sender struct {
		names  []string
		raw    string
		count  int
		lastAt *time.Time
	}
	senders := make(map[string]*sender)
	var emails []string
	for _, ga := range addrs {
		name, email := ParseEmailAddr(ga.raw)
		if email == "" {
			continue
		}
		s := senders[email]
		if s == nil {
			s = &sender{}
			senders[email] = s
			emails = append(emails, email)
		}
		if name != "" {
			s.names = append(s.names, name)
		}
		s.raw = ga.raw
		s.count += ga.count
		if t := parseGmailDate(ga.lastAtRaw.String); t != nil && (s.lastAt == nil || t.After(*s.lastAt)) {
			s.lastAt = t
		}
	}

	for _, email := range emails {
		s := senders[email]
		name := ""
		if len(s.names) > 0 {
			name = s.names[len(s.names)-1]
		}

		existing, err := FindContactByIdentity(contactsDB, "email", email)
		if err != nil {
			slog.Error("contacts: find by email", "email", email, "error", err)
			result.Errors++
			continue
		}

		var contactID int64
		if existing != nil {
			contactID = existing.ID
			result.Linked++
		} else {
			contactID, err = CreateContact(contactsDB, bestName(name, email))
			if err != nil {
				slog.Error("contacts: create from gmail", "email", email, "error", err)
				result.Errors++
				continue
			}
			result.Created++
		}

		if err := UpsertIdentity(contactsDB, &Identity{
			ContactID: contactID, Source: "gmail", IdentityType: "email",
			IdentityValue: email, DisplayName: name, RawValue: s.raw,
		}); err != nil {
			result.Errors++
			continue
		}

		for _, alias := range s.names {
			_ = AddAlias(contactsDB, contactID, alias, "gmail")
		}

		if err := UpsertInteraction(contactsDB, contactID, "gmail", s.count, s.lastAt); err != nil {
			slog.Error("contacts: gmail interaction", "email", email, "error", err)
		}
	}

	return result, nil
}

func parseGmailDate(raw string) *time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02 15:04:05 -0700 MST"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return &t
		}
	}
	return nil
}
