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

	var named, partial []User
	for _, u := range users {
		if u.Deleted {
			continue
		}
		var profile UserProfile
		if u.Profile != nil {
			profile = *u.Profile
		}
		if u.Name == handle || strings.EqualFold(profile.Email, ref) {
			return u.ID, nil
		}
		names := []string{profile.DisplayName, profile.RealName, u.RealName}
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, handle) }) {
			named = append(named, u)
		} else if strings.Contains(strings.ToLower(strings.Join(append(names, u.Name), "\n")), strings.ToLower(handle)) {
			partial = append(partial, u)
		}
	}
	if len(named) == 1 {
		return named[0].ID, nil
	}
	if len(named) > 1 {
		return "", fmt.Errorf("user %q matches several people: %s; pass a user ID", ref, describeUsers(named))
	}
	if len(partial) > 0 {
		return "", fmt.Errorf("user %q not found; similar: %s", ref, describeUsers(partial))
	}
	return "", fmt.Errorf("user %q not found", ref)
}

func describeUsers(users []User) string {
	const maxListed = 10
	var out []string
	for _, u := range users[:min(len(users), maxListed)] {
		name := u.RealName
		if name == "" && u.Profile != nil {
			name = u.Profile.RealName
		}
		out = append(out, fmt.Sprintf("%s (@%s, %s)", name, u.Name, u.ID))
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
