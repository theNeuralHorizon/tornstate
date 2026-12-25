package tornstate_test

import (
	"fmt"
	"log"

	"github.com/theNeuralHorizon/tornstate"
)

// save replaces config by writing a temporary file and renaming it over the
// old one. syncFile says whether the new contents are synced before the rename.
func save(d *tornstate.Disk, text string, syncFile bool) error {
	if err := d.WriteAt("tmp", 0, []byte(text)); err != nil {
		return err
	}
	if syncFile {
		if err := d.Sync("tmp"); err != nil {
			return err
		}
	}
	if err := d.Rename("tmp", "config"); err != nil {
		return err
	}
	d.SyncDir()
	return nil
}

// config must be missing, or hold one complete version.
func complete(files tornstate.Files, _ []string) error {
	text, ok := files["config"]
	if ok && string(text) != "old!" && string(text) != "new!" {
		return fmt.Errorf("config is %q", text)
	}
	return nil
}

func ExampleExplore() {
	for _, syncFile := range []bool{false, true} {
		d := tornstate.NewDisk()
		for _, text := range []string{"old!", "new!"} {
			if err := save(d, text, syncFile); err != nil {
				log.Fatal(err)
			}
		}
		_, err := tornstate.Explore(d, 0, complete)
		fmt.Printf("sync before rename: %v, broken: %v\n", syncFile, err != nil)
	}
	// Output:
	// sync before rename: false, broken: true
	// sync before rename: true, broken: false
}
