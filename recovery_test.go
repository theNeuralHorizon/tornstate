package tornstate

import (
	"errors"
	"fmt"
	"testing"
)

// deposit logs a change to a balance of 100, then promises it.
func deposit(t *testing.T, logged byte) *Disk {
	t.Helper()
	d := NewDisk()
	must(t, d.WriteAt("balance", 0, []byte{100}))
	must(t, d.Sync("balance"))
	must(t, d.WriteAt("log", 0, []byte{0}))
	must(t, d.Sync("log"))
	d.SyncDir()
	d.Ack("open")
	must(t, d.WriteAt("log", 0, []byte{logged}))
	must(t, d.Sync("log"))
	d.Ack("deposit")
	return d
}

func recoverBalance(apply func(balance, logged byte) byte) Recover {
	return func(d *Disk) error {
		log, err := d.ReadFile("log")
		if err != nil || len(log) == 0 || log[0] == 0 {
			return nil
		}
		balance, err := d.ReadFile("balance")
		if err != nil {
			return err
		}
		return errors.Join(
			d.WriteAt("balance", 0, []byte{apply(balance[0], log[0])}),
			d.Sync("balance"),
			d.WriteAt("log", 0, []byte{0}),
			d.Sync("log"),
		)
	}
}

func checkBalance(files Files, acked []string) error {
	if len(acked) == 0 {
		return nil
	}
	got := files["balance"][0]
	if got == 110 || (got == 100 && len(acked) == 1) {
		return nil
	}
	return fmt.Errorf("balance is %d after promises %q", got, acked)
}

func TestExploreRecovery(t *testing.T) {
	add := recoverBalance(func(balance, logged byte) byte { return balance + logged })
	set := recoverBalance(func(_, logged byte) byte { return logged })

	// One clean recovery hides the bug: adding is only wrong when it happens twice.
	d := deposit(t, 10)
	_, err := Explore(d, 0, func(files Files, acked []string) error {
		r := diskFrom(files)
		if err := add(r); err != nil {
			return err
		}
		return checkBalance(r.files, acked)
	})
	must(t, err)

	var f *Failure
	if _, err := ExploreRecovery(d, 0, add, checkBalance); !errors.As(err, &f) {
		t.Fatalf("adding twice was not caught: %v", err)
	}
	t.Log(f)

	res, err := ExploreRecovery(deposit(t, 110), 0, set, checkBalance)
	must(t, err)
	t.Logf("%d states", res.States)
}

func TestExploreRecoveryReportsRecoveryErrors(t *testing.T) {
	want := errors.New("cannot recover")
	_, err := ExploreRecovery(NewDisk(), 0, func(*Disk) error { return want },
		func(Files, []string) error { return nil })
	if !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
}

func TestExploreRecoveryLimitCoversNestedStates(t *testing.T) {
	d := deposit(t, 110)
	set := recoverBalance(func(_, logged byte) byte { return logged })
	res, err := ExploreRecovery(d, 0, set, checkBalance)
	must(t, err)
	if _, err := ExploreRecovery(d, res.States, set, checkBalance); err != nil {
		t.Fatalf("exact limit refused: %v", err)
	}
	_, err = ExploreRecovery(d, res.States-1, set, checkBalance)
	var f *Failure
	if !errors.Is(err, ErrTooManyStates) || errors.As(err, &f) {
		t.Fatalf("want a plain ErrTooManyStates, got %v", err)
	}
}
