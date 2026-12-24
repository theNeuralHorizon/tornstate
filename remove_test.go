package tornstate

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

func TestExploreRemoveNeedsTheNewFileFirst(t *testing.T) {
	// Deleting the old snapshot is only safe once the new one's name is durable.
	for _, syncNameFirst := range []bool{false, true} {
		d := NewDisk()
		must(t, d.WriteAt("snap1", 0, []byte("data")))
		must(t, d.Sync("snap1"))
		d.SyncDir()
		d.Ack("saved")
		if syncNameFirst {
			must(t, d.WriteAt("snap2", 0, []byte("data")))
			must(t, d.Sync("snap2"))
			d.SyncDir()
			must(t, d.Remove("snap1"))
		} else {
			must(t, d.Remove("snap1"))
			must(t, d.WriteAt("snap2", 0, []byte("data")))
			must(t, d.Sync("snap2"))
			d.SyncDir()
		}
		_, err := Explore(d, 0, func(files Files, acked []string) error {
			if len(acked) > 0 && string(files["snap1"]) != "data" && string(files["snap2"]) != "data" {
				return errors.New("no complete snapshot left")
			}
			return nil
		})
		if syncNameFirst != (err == nil) {
			t.Fatalf("syncNameFirst=%v: got %v", syncNameFirst, err)
		}
	}
}

func TestExploreTruncateIsNotDurableUntilSync(t *testing.T) {
	d := NewDisk()
	must(t, d.WriteAt("f", 0, []byte("abcd")))
	must(t, d.Sync("f"))
	d.SyncDir()
	d.Ack("ready")
	must(t, d.Truncate("f", 1))
	before := map[string]bool{}
	_, err := Explore(d, 0, func(files Files, acked []string) error {
		if len(acked) > 0 {
			before[string(files["f"])] = true
		}
		return nil
	})
	must(t, err)
	if len(before) != 2 || !before["abcd"] || !before["a"] {
		t.Fatalf("want old and truncated contents only, got %v", before)
	}

	must(t, d.Sync("f"))
	d.Ack("cut")
	_, err = Explore(d, 0, func(files Files, acked []string) error {
		if len(acked) == 2 && string(files["f"]) != "a" {
			return fmt.Errorf("truncate lost: %q", files["f"])
		}
		return nil
	})
	must(t, err)
}

func TestTruncateGrowsWithZeros(t *testing.T) {
	d := NewDisk()
	must(t, d.WriteAt("f", 0, []byte("a")))
	must(t, d.Truncate("f", 3))
	got, err := d.ReadFile("f")
	must(t, err)
	if string(got) != "a\x00\x00" {
		t.Fatalf("got %q", got)
	}
}

func TestRemoveAndTruncateErrors(t *testing.T) {
	d := NewDisk()
	for name, err := range map[string]error{"remove": d.Remove("x"), "truncate": d.Truncate("x", 0)} {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	must(t, d.WriteAt("x", 0, []byte("a")))
	if d.Truncate("x", -1) == nil {
		t.Error("negative size accepted")
	}
	must(t, d.Remove("x"))
	if _, err := d.ReadFile("x"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("removed file still readable: %v", err)
	}
}

func TestExploreRemoveIsDurableOnlyAfterSyncDir(t *testing.T) {
	for _, syncDir := range []bool{false, true} {
		d := NewDisk()
		must(t, d.WriteAt("f", 0, []byte("a")))
		must(t, d.Sync("f"))
		d.SyncDir()
		must(t, d.Remove("f"))
		if syncDir {
			d.SyncDir()
		}
		d.Ack("removed")
		present, absent := false, false
		_, err := Explore(d, 0, func(files Files, acked []string) error {
			if len(acked) > 0 {
				_, ok := files["f"]
				present, absent = present || ok, absent || !ok
			}
			return nil
		})
		must(t, err)
		if !absent || present == syncDir {
			t.Fatalf("syncDir=%v: present=%v absent=%v", syncDir, present, absent)
		}
	}
}
