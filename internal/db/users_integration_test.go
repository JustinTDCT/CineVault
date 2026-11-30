package db

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Accounts and sessions: one owner, unique emails, a disabled account's
// sessions gone, a password change signing other devices out, profile
// sessions ending with their device.
func TestIntegrationAccounts(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.CountUsers(ctx); n != 0 {
		t.Fatalf("%d users before setup", n)
	}
	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: " Justin@Example.com ",
		PasswordHash: "pw", PINHash: "pin"})
	if err != nil || owner.Email != "justin@example.com" || !owner.IsAdmin || !owner.HasPIN {
		t.Fatalf("owner %+v %v", owner, err)
	}
	if _, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Two", Email: "two@example.com", PasswordHash: "pw"}); !errors.Is(err, catalog.ErrConflict) {
		t.Errorf("second owner: %v", err)
	}
	sam, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserMember, Name: "Sam", Email: "sam@example.com", PasswordHash: "pw2", PINHash: "pin2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserMember, Name: "Sam again", Email: "SAM@example.com", PasswordHash: "pw"}); !errors.Is(err, catalog.ErrConflict) {
		t.Errorf("same email: %v", err)
	}
	if u, hash, err := d.UserForSignIn(ctx, "SAM@example.com"); err != nil || u.ID != sam.ID || hash != "pw2" {
		t.Errorf("sign in lookup: %+v %q %v", u, hash, err)
	}
	if list, _ := d.Users(ctx); len(list) != 2 || list[0].Kind != catalog.UserOwner {
		t.Errorf("users %+v", list)
	}

	exp := time.Now().Add(time.Hour)
	dev1, dev2, prof := []byte("device-one-sum-xxxxxxxxxxxxxxxxx"), []byte("device-two-sum-xxxxxxxxxxxxxxxxx"), []byte("profile-sum-xxxxxxxxxxxxxxxxxxxx")
	for _, dv := range [][]byte{dev1, dev2} {
		if err := d.CreateDeviceSession(ctx, dv, sam.ID, exp); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.CreateProfileSession(ctx, prof, dev1, sam.ID, exp); err != nil {
		t.Fatal(err)
	}
	if p, err := d.ProfileSession(ctx, prof); err != nil || p.UserID != sam.ID || !bytes.Equal(p.DeviceSum, dev1) {
		t.Fatalf("profile session %+v %v", p, err)
	}
	// A password change keeps the device that made it.
	if err := d.SetPassword(ctx, sam.ID, "pw3", dev1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.DeviceSession(ctx, dev2); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("other device still signed in: %v", err)
	}
	if _, err := d.DeviceSession(ctx, dev1); err != nil {
		t.Errorf("own device signed out: %v", err)
	}
	// Disabling signs out everywhere.
	off := true
	if u, err := d.UpdateUser(ctx, sam.ID, catalog.UserUpdate{Disabled: &off}); err != nil || !u.Disabled {
		t.Fatalf("disable %+v %v", u, err)
	}
	if _, err := d.ProfileSession(ctx, prof); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("profile kept after disable: %v", err)
	}
	on := false
	if u, _ := d.UpdateUser(ctx, sam.ID, catalog.UserUpdate{Disabled: &on}); u.Disabled {
		t.Error("enable")
	}
	// Expired sessions go; the owner can't be deleted.
	if err := d.CreateDeviceSession(ctx, dev2, owner.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n, err := d.DeleteExpiredSessions(ctx); err != nil || n != 1 {
		t.Errorf("expired: %d %v", n, err)
	}
	if err := d.DeleteUser(ctx, owner.ID); !errors.Is(err, catalog.ErrConflict) {
		t.Errorf("delete owner: %v", err)
	}
	if err := d.DeleteUser(ctx, sam.ID); err != nil {
		t.Error(err)
	}
}
