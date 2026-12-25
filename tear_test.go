package tornstate

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestExploreTearsSmallWritesAtEveryByte(t *testing.T) {
	d := NewDisk()
	must(t, d.WriteAt("log", 0, nil))
	d.SyncDir()
	must(t, d.Append("log", []byte("12:helloworld!!")))
	// Half a record still has its colon, so only an early tear breaks this reader.
	_, err := Explore(d, 0, func(files Files, _ []string) error {
		if log := files["log"]; len(log) > 0 && !bytes.Contains(log, []byte(":")) {
			return errors.New("no length prefix")
		}
		return nil
	})
	var failure *Failure
	if !errors.As(err, &failure) {
		t.Fatalf("missed the tear inside the length: %v", err)
	}
	if !strings.Contains(err.Error(), "torn after 1 of 15 bytes") {
		t.Fatalf("unclear report: %v", err)
	}
}

func TestExploreFallsBackToHalfTears(t *testing.T) {
	ok := func(Files, []string) error { return nil }
	few, many := NewDisk(), NewDisk()
	must(t, few.Append("f", []byte("12345678")))
	for range 8 {
		must(t, many.Append("f", []byte("12345678")))
	}
	for _, tt := range []struct {
		d    *Disk
		half bool
	}{{few, false}, {many, true}} {
		res, err := Explore(tt.d, 0, ok)
		must(t, err)
		if (res.HalfTearPoints > 0) != tt.half {
			t.Errorf("HalfTearPoints = %d, want half tears: %v", res.HalfTearPoints, tt.half)
		}
	}
}
