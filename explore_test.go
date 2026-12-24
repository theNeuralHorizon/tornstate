package tornstate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Each saver replaces "old!" with "new!" in a file named config.
type saver func(t *testing.T, d *Disk)

func seeded(t *testing.T) *Disk {
	t.Helper()
	d := NewDisk()
	must(t, d.WriteAt("config", 0, []byte("old!")))
	must(t, d.Sync("config"))
	d.SyncDir()
	d.Ack("old")
	return d
}

func overwrite(t *testing.T, d *Disk) {
	must(t, d.WriteAt("config", 0, []byte("new!")))
	must(t, d.Sync("config"))
	d.Ack("new")
}

func replaceWith(syncFile, syncDir bool) saver {
	return func(t *testing.T, d *Disk) {
		must(t, d.WriteAt("tmp", 0, []byte("new!")))
		if syncFile {
			must(t, d.Sync("tmp"))
		}
		must(t, d.Rename("tmp", "config"))
		if syncDir {
			d.SyncDir()
		}
		d.Ack("new")
	}
}

func checkConfig(files Files, acked []string) error {
	got := string(files["config"])
	if len(acked) == 0 {
		return nil
	}
	if acked[len(acked)-1] == "new" && got != "new!" {
		return fmt.Errorf("promised new, found %q", got)
	}
	if got != "old!" && got != "new!" {
		return fmt.Errorf("found %q", got)
	}
	return nil
}

func TestExploreSavingAFile(t *testing.T) {
	cases := []struct {
		name string
		save saver
		safe bool
	}{
		{"overwrite in place", overwrite, false},
		{"rename, no sync", replaceWith(false, false), false},
		{"rename, directory sync only", replaceWith(false, true), false},
		{"rename, file sync only", replaceWith(true, false), false},
		{"rename, both syncs", replaceWith(true, true), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := seeded(t)
			c.save(t, d)
			res, err := Explore(d, 0, checkConfig)
			var f *Failure
			if c.safe && err != nil {
				t.Fatalf("want safe, got %v", err)
			}
			if !c.safe && !errors.As(err, &f) {
				t.Fatalf("want a crash failure, got %v", err)
			}
			t.Logf("%d states, %v", res.States, err)
		})
	}
}

func record(payload string, sum bool) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(payload)))
	if sum {
		b = binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE([]byte(payload)))
	}
	return append(b, payload...)
}

func recoverLog(log []byte, sum bool) []string {
	header := 4
	if sum {
		header = 8
	}
	var out []string
	for len(log) >= header {
		n := int(binary.LittleEndian.Uint32(log))
		if n == 0 || n > len(log)-header {
			break
		}
		body := log[header : header+n]
		if sum && crc32.ChecksumIEEE(body) != binary.LittleEndian.Uint32(log[4:]) {
			break
		}
		out = append(out, string(body))
		log = log[header+n:]
	}
	return out
}

func TestExploreChecksummedLogIsSafe(t *testing.T) {
	d := NewDisk()
	must(t, d.WriteAt("log", 0, nil))
	d.SyncDir()
	want := []string{"apple", "berry", "cherry"}
	for _, w := range want {
		rec := record(w, true)
		header := len(rec) - len(w)
		must(t, d.Append("log", rec[:header]))
		must(t, d.Append("log", rec[header:]))
		must(t, d.Sync("log"))
		d.Ack(w)
	}
	_, err := Explore(d, 0, func(files Files, acked []string) error {
		got := recoverLog(files["log"], true)
		if len(got) < len(acked) {
			return fmt.Errorf("lost records: promised %q, found %q", acked, got)
		}
		for i, g := range got {
			if g != want[i] {
				return fmt.Errorf("record %d is %q, want %q", i, g, want[i])
			}
		}
		return nil
	})
	must(t, err)
}

func TestExplorePreallocatedLogWithoutChecksum(t *testing.T) {
	for _, sum := range []bool{false, true} {
		d := NewDisk()
		must(t, d.WriteAt("log", 0, make([]byte, 32)))
		must(t, d.Sync("log"))
		d.SyncDir()
		rec := record("apple", sum)
		must(t, d.WriteAt("log", 0, rec[:len(rec)-5]))
		must(t, d.WriteAt("log", len(rec)-5, rec[len(rec)-5:]))
		must(t, d.Sync("log"))
		d.Ack("apple")
		_, err := Explore(d, 0, func(files Files, acked []string) error {
			got := recoverLog(files["log"], sum)
			if len(got) > 0 && got[0] != "apple" {
				return fmt.Errorf("replayed garbage %q", got[0])
			}
			if len(acked) > 0 && len(got) == 0 {
				return errors.New("lost a promised record")
			}
			return nil
		})
		if sum != (err == nil) {
			t.Fatalf("checksum=%v: got %v", sum, err)
		}
	}
}

func TestExploreStopsAtLimitInsteadOfClaimingSafety(t *testing.T) {
	d := NewDisk()
	for i := range 30 {
		must(t, d.WriteAt("f", i, []byte{byte(i + 1)}))
	}
	_, err := Explore(d, 50, func(Files, []string) error { return nil })
	if !errors.Is(err, ErrTooManyStates) {
		t.Fatalf("want ErrTooManyStates, got %v", err)
	}
}

func TestCheckCannotCorruptLaterStates(t *testing.T) {
	d := seeded(t)
	_, err := Explore(d, 0, func(files Files, acked []string) error {
		if len(acked) > 0 && string(files["config"]) != "old!" {
			return fmt.Errorf("found %q", files["config"])
		}
		for _, data := range files {
			clear(data)
		}
		return nil
	})
	must(t, err)
}

func TestDiskErrors(t *testing.T) {
	d := NewDisk()
	_, readErr := d.ReadFile("x")
	for name, err := range map[string]error{
		"read": readErr, "sync": d.Sync("x"), "rename": d.Rename("x", "y"),
	} {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if d.WriteAt("x", -1, nil) == nil {
		t.Error("negative offset accepted")
	}
	must(t, d.WriteAt("x", 2, []byte("hi")))
	got, err := d.ReadFile("x")
	must(t, err)
	if string(got) != "\x00\x00hi" {
		t.Errorf("got %q", got)
	}
}

func TestFailureUnwraps(t *testing.T) {
	want := errors.New("broken")
	_, err := Explore(NewDisk(), 0, func(Files, []string) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
	t.Log(err)
}
