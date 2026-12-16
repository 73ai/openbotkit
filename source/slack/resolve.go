package slack

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var slackURLChannelRe = regexp.MustCompile(`/archives/([A-Z0-9]+)`)

type Resolver struct {
	api API

	mu       sync.Mutex
	channels []Channel
	users    []User
}

func NewResolver(api API) *Resolver {
	return &Resolver{api: api}
}

func (r *Resolver) ResolveChannel(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)

	// Already a channel ID (C/G/D prefix + alphanumeric).
	if isChannelID(ref) {
		return ref, nil
	}

	// Slack URL: https://team.slack.com/archives/C0123ABC
	if m := slackURLChannelRe.FindStringSubmatch(ref); len(m) == 2 {
		return m[1], nil
	}

	// Channel name with or without #.
	name := strings.TrimPrefix(ref, "#")
	channels, err := r.loadChannels(ctx)
	if err != nil {
		return "", fmt.Errorf("resolve channel %q: %w", ref, err)
	}
	for _, ch := range channels {
		if ch.Name == name {
			return ch.ID, nil
		}
	}
	return "", fmt.Errorf("channel %q not found", ref)
}

func (r *Resolver) ResolveUser(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)

	// Already a user ID.
	if isUserID(ref) {
		return ref, nil
	}

	if strings.Trim(ref, "@ ") == "" {
		return "", fmt.Errorf("empty user reference %q", ref)
	}

	users, err := r.loadUsers(ctx)
	if err != nil {
		return "", fmt.Errorf("resolve user %q: %w", ref, err)
	}

	handle := strings.TrimPrefix(ref, "@")
	matches := matchUsers(users, handle)
	for _, u := range matches {
		if u.Profile != nil && u.Profile.Email != "" && strings.EqualFold(u.Profile.Email, ref) {
			return u.ID, nil
		}
	}
	switch {
	case len(matches) == 0:
		return "", fmt.Errorf("user %q not found", ref)
	case len(matches) > 1:
		return "", fmt.Errorf("user %q matches several people: %s; pass a user ID", ref, describeUsers(matches))
	case !slices.ContainsFunc(matches[0].names(), func(n string) bool { return strings.EqualFold(n, handle) }):
		return "", fmt.Errorf("user %q not found; similar: %s", ref, describeUsers(matches))
	}
	return matches[0].ID, nil
}

// FindUsers returns the active users whose names, handle or email contain
// every word of query.
func (r *Resolver) FindUsers(ctx context.Context, query string) ([]User, error) {
	query = strings.TrimPrefix(strings.TrimSpace(query), "@")
	if query == "" {
		return nil, fmt.Errorf("empty user search")
	}
	users, err := r.loadUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return matchUsers(users, query), nil
}

func matchUsers(users []User, query string) []User {
	words := strings.Fields(strings.ToLower(query))
	var matches []User
	for _, u := range users {
		text := u.names()
		if u.Profile != nil {
			text = append(text, u.Profile.Email)
		}
		joined := strings.ToLower(strings.Join(text, "\n"))
		if !u.Deleted && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(joined, w) }) {
			matches = append(matches, u)
		}
	}
	return matches
}

func (u User) names() []string {
	names := []string{u.Name, u.RealName, u.DisplayName}
	if u.Profile != nil {
		names = append(names, u.Profile.RealName, u.Profile.DisplayName)
	}
	return names
}

func (u User) FullName() string {
	if u.RealName == "" && u.Profile != nil {
		return u.Profile.RealName
	}
	return u.RealName
}

func describeUsers(users []User) string {
	const maxListed = 10
	var out []string
	for _, u := range users[:min(len(users), maxListed)] {
		out = append(out, fmt.Sprintf("%s (@%s, %s)", u.FullName(), u.Name, u.ID))
	}
	if len(users) > maxListed {
		out = append(out, fmt.Sprintf("and %d more", len(users)-maxListed))
	}
	return strings.Join(out, ", ")
}

func (r *Resolver) loadChannels(ctx context.Context) ([]Channel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.channels != nil {
		return r.channels, nil
	}
	channels, err := r.api.ConversationsList(ctx)
	if err != nil {
		return nil, err
	}
	r.channels = channels
	return channels, nil
}

func (r *Resolver) loadUsers(ctx context.Context) ([]User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.users != nil {
		return r.users, nil
	}
	users, err := r.api.UsersList(ctx)
	if err != nil {
		return nil, err
	}
	r.users = users
	return users, nil
}

func isChannelID(s string) bool {
	if len(s) < 2 {
		return false
	}
	if s[0] != 'C' && s[0] != 'G' && s[0] != 'D' {
		return false
	}
	for _, c := range s[1:] {
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func isUserID(s string) bool {
	if len(s) < 2 {
		return false
	}
	if s[0] != 'U' && s[0] != 'W' {
		return false
	}
	for _, c := range s[1:] {
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}
