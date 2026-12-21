package contacts

import (
	"testing"
	"time"

	gmailsrc "github.com/73ai/openbotkit/source/gmail"
	wasrc "github.com/73ai/openbotkit/source/whatsapp"
)

func TestResyncOfUnchangedSourcesWritesNothing(t *testing.T) {
	contactsDB := testDB(t)
	contactsDB.SetMaxOpenConns(1)
	gmailDB := openSourceDB(t, gmailsrc.Migrate)
	waDB := openSourceDB(t, wasrc.Migrate)
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)

	for i, from := range []string{"Asha Rao <asha@example.com>", "asha@example.com", "Asha R <Asha@Example.com>"} {
		if _, err := gmailDB.Exec(`INSERT INTO emails (message_id, account, from_addr, to_addr, date) VALUES (?, 'me@example.com', ?, 'me@example.com', ?)`,
			i, from, at.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := wasrc.SaveContact(waDB, &wasrc.Contact{Account: "default", JID: "919800000001@s.whatsapp.net", Phone: "919800000001", FullName: "Asha Rao", PushName: "asha"}); err != nil {
		t.Fatal(err)
	}
	if err := wasrc.SaveMessage(waDB, &wasrc.Message{Account: "default", MessageID: "m1", ChatJID: "919800000001@s.whatsapp.net", SenderJID: "919800000001@s.whatsapp.net", Text: "hi", Timestamp: at}); err != nil {
		t.Fatal(err)
	}
	people := []applePerson{
		{firstName: "Asha", lastName: "Rao", phones: []string{"+91 98000 00001"}, emails: []string{"asha@example.com"}},
		{firstName: "Plumber"},
		{firstName: "Priya", lastName: "Shah", phones: []string{"n/a"}},
	}
	sync := func() (created int) {
		t.Helper()
		gmail, err := syncFromGmail(contactsDB, gmailDB)
		if err != nil {
			t.Fatal(err)
		}
		whatsapp, err := syncFromWhatsApp(contactsDB, waDB)
		if err != nil {
			t.Fatal(err)
		}
		apple := &SyncResult{}
		for _, p := range people {
			if err := importApplePerson(contactsDB, p, apple); err != nil {
				t.Fatal(err)
			}
		}
		return gmail.Created + whatsapp.Created + apple.Created
	}
	written := func() (n int) {
		t.Helper()
		if err := contactsDB.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	sync()
	sync()
	before := written()
	if created := sync(); created != 0 {
		t.Errorf("created %d contacts from unchanged sources", created)
	}
	if n := written() - before; n != 0 {
		t.Errorf("rewrote %d unchanged rows", n)
	}

	asha, err := FindContactByIdentity(contactsDB, "email", "asha@example.com")
	if err != nil || asha == nil {
		t.Fatalf("asha: %v, %v", asha, err)
	}
	for _, i := range asha.Interactions {
		if i.Channel == "gmail" && (i.MessageCount != 3 || i.LastInteractionAt == nil || !i.LastInteractionAt.Equal(at.Add(2*time.Hour))) {
			t.Errorf("gmail interaction = %+v, want all 3 emails and the latest date", i)
		}
	}
}

func TestPersonWithoutPhoneOrEmailStaysApartFromNamesake(t *testing.T) {
	db := testDB(t)
	result := &SyncResult{}
	for _, p := range []applePerson{{firstName: "Ravi", phones: []string{"+919800000002"}}, {firstName: "Ravi"}, {firstName: "Ravi"}} {
		if err := importApplePerson(db, p, result); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := CountContacts(db); n != 2 {
		t.Errorf("contacts = %d, want the one with a phone and the one without", n)
	}
}
