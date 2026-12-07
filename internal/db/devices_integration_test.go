package db

import (
	"context"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

func TestIntegrationDevices(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: "j@example.com", PasswordHash: "pw", PINHash: "p"})
	if err != nil {
		t.Fatal(err)
	}
	joe, _ := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserMember, Name: "Joe", Email: "joe@example.com", PasswordHash: "pw"})
	mine, his := []byte("device-a-sum-32-bytes-long......"), []byte("device-b-sum-32-bytes-long......")
	if err := d.CreateDeviceSession(ctx, mine, owner.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	d.CreateDeviceSession(ctx, his, joe.ID, time.Now().Add(time.Hour))
	if err := d.NoteDevice(ctx, mine, "8.8.8.8", false, "Firefox"); err != nil {
		t.Fatal(err)
	}
	ds, err := d.Devices(ctx, owner.ID)
	if err != nil || len(ds) != 1 || ds[0].LastIP != "8.8.8.8" || ds[0].LastHome || ds[0].UserAgent != "Firefox" || ds[0].UserName != "Justin" {
		t.Fatalf("devices %+v %v", ds, err)
	}
	if all, _ := d.Devices(ctx, 0); len(all) != 2 {
		t.Errorf("everyone's: %d", len(all))
	}
	id, _ := d.DeviceID(ctx, mine)
	if id != ds[0].ID {
		t.Errorf("id %d", id)
	}
	// Joe can't sign out mine; I can.
	if ok, _ := d.SignOutDevice(ctx, id, joe.ID); ok {
		t.Error("someone else signed out my device")
	}
	if ok, err := d.SignOutDevice(ctx, id, owner.ID); !ok || err != nil {
		t.Errorf("sign out: %v %v", ok, err)
	}
	if left, _ := d.Devices(ctx, 0); len(left) != 1 {
		t.Errorf("after signing out: %d", len(left))
	}
}
