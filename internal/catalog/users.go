package catalog

import (
	"context"
	"time"
)

// Kinds of account (accounts-and-sharing spec §2).
const (
	UserOwner  = "owner"
	UserMember = "member"
	UserChild  = "child"
	UserGuest  = "guest"
)

// User is an account as the API shows it: never its password or PIN.
type User struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Email     string    `json:"email,omitempty"`
	IsAdmin   bool      `json:"is_admin"`
	HasPIN    bool      `json:"has_pin"`
	Disabled  bool      `json:"disabled"`
	CreatedAt time.Time `json:"created_at"`
	// ParentID is a child's parent; ExpiresAt a guest's end date (nil: none).
	ParentID  *int64     `json:"parent_id,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// SwitchNeedsPIN is a child's "Require PIN to switch users": leaving
	// their profile needs a grown-up's PIN.
	SwitchNeedsPIN bool `json:"switch_needs_pin"`
}

// Expired reports whether a guest's end date has passed.
func (u User) Expired(now time.Time) bool { return u.ExpiresAt != nil && !now.Before(*u.ExpiresAt) }

// Household reports whether the account belongs to the server's household
// (shown in "Who's watching?"), as guests don't.
func (u User) Household() bool {
	return u.Kind == UserOwner || u.Kind == UserMember || u.Kind == UserChild
}

// NewUser is an account to create, with its secrets already hashed.
type NewUser struct {
	Kind         string
	Name         string
	Email        string
	PasswordHash string
	PINHash      string
	IsAdmin      bool
	ParentID     *int64
	ExpiresAt    *time.Time
}

// UserUpdate changes an account; nil fields stay as they are.
type UserUpdate struct {
	Name     *string `json:"name"`
	Email    *string `json:"email"`
	IsAdmin  *bool   `json:"is_admin"`
	Disabled *bool   `json:"disabled"`
	// Expires is a guest's end date, "YYYY-MM-DD" ("" takes it away).
	Expires *string `json:"expires"`
	// SwitchNeedsPIN is a child's "Require PIN to switch users".
	SwitchNeedsPIN *bool `json:"switch_needs_pin"`
}

// Session is a signed-in device, or a profile chosen on one.
type Session struct {
	UserID     int64
	LastSeenAt time.Time
	ExpiresAt  time.Time
	// DeviceSum is a profile session's device (nil for a device session).
	DeviceSum []byte
}

type personKey struct{}

// WithPerson marks ctx as made on behalf of one person, whose watch
// progress title reads and progress saves use.
func WithPerson(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, personKey{}, userID)
}

// Person returns the person ctx is for, or nil when it's no one in
// particular (a server without accounts, or work in the background).
func Person(ctx context.Context) *int64 {
	if id, ok := ctx.Value(personKey{}).(int64); ok {
		return &id
	}
	return nil
}
