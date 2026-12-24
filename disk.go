// Package tornstate finds storage bugs that only appear after a power cut.
//
// Code under test writes to a recording Disk. Explore then rebuilds the disk
// states a crash could leave behind and runs a recovery check on each one.
package tornstate

import (
	"fmt"
	"io/fs"
	"maps"
)

type opKind int

const (
	opWrite opKind = iota
	opSync
	opRename
	opRemove
	opTruncate
	opSyncDir
	opAck
)

type op struct {
	kind opKind
	name string
	to   string
	off  int // for a truncate, the new size
	data []byte
}

func (o op) String() string {
	switch o.kind {
	case opWrite:
		return fmt.Sprintf("write %s [%d:%d]", o.name, o.off, o.off+len(o.data))
	case opSync:
		return "sync " + o.name
	case opRename:
		return fmt.Sprintf("rename %s -> %s", o.name, o.to)
	case opRemove:
		return "remove " + o.name
	case opTruncate:
		return fmt.Sprintf("truncate %s to %d", o.name, o.off)
	case opSyncDir:
		return "syncdir"
	default:
		return "ack " + o.name
	}
}

// Disk is a flat, in-memory directory that records every operation.
// It is not safe for concurrent use.
type Disk struct {
	base  Files // durable before the first operation
	files map[string][]byte
	ops   []op
}

// NewDisk returns an empty disk.
func NewDisk() *Disk { return &Disk{files: map[string][]byte{}} }

// WriteAt writes data at off, creating or growing the file as needed.
func (d *Disk) WriteAt(name string, off int, data []byte) error {
	if off < 0 {
		return fmt.Errorf("write %s: negative offset %d", name, off)
	}
	d.record(op{kind: opWrite, name: name, off: off, data: append([]byte(nil), data...)})
	d.files[name] = splice(d.files[name], off, data)
	return nil
}

// Append writes data at the end of the file.
func (d *Disk) Append(name string, data []byte) error {
	return d.WriteAt(name, len(d.files[name]), data)
}

// Sync makes the file's contents durable. It does not make its name durable:
// use SyncDir for that.
func (d *Disk) Sync(name string) error {
	if _, ok := d.files[name]; !ok {
		return fmt.Errorf("sync %s: %w", name, fs.ErrNotExist)
	}
	d.record(op{kind: opSync, name: name})
	return nil
}

// Rename atomically replaces to with name. It is durable only after SyncDir.
func (d *Disk) Rename(name, to string) error {
	data, ok := d.files[name]
	if !ok {
		return fmt.Errorf("rename %s: %w", name, fs.ErrNotExist)
	}
	if name == to {
		return nil
	}
	d.record(op{kind: opRename, name: name, to: to})
	next := maps.Clone(d.files)
	delete(next, name)
	next[to] = data
	d.files = next
	return nil
}

// Remove deletes the file. It is durable only after SyncDir.
func (d *Disk) Remove(name string) error {
	if _, ok := d.files[name]; !ok {
		return fmt.Errorf("remove %s: %w", name, fs.ErrNotExist)
	}
	d.record(op{kind: opRemove, name: name})
	next := maps.Clone(d.files)
	delete(next, name)
	d.files = next
	return nil
}

// Truncate cuts the file to size, or grows it with zeros. It is durable only
// after Sync.
func (d *Disk) Truncate(name string, size int) error {
	data, ok := d.files[name]
	if !ok {
		return fmt.Errorf("truncate %s: %w", name, fs.ErrNotExist)
	}
	if size < 0 {
		return fmt.Errorf("truncate %s: negative size %d", name, size)
	}
	d.record(op{kind: opTruncate, name: name, off: size})
	d.files[name] = resize(data, size)
	return nil
}

// SyncDir makes creations, renames and removals durable.
func (d *Disk) SyncDir() { d.record(op{kind: opSyncDir}) }

// Ack records a promise to the outside world, such as "this write is saved".
// A check receives every promise made before the crash.
func (d *Disk) Ack(label string) { d.record(op{kind: opAck, name: label}) }

// ReadFile returns a copy of the file's current contents.
func (d *Disk) ReadFile(name string) ([]byte, error) {
	data, ok := d.files[name]
	if !ok {
		return nil, fmt.Errorf("read %s: %w", name, fs.ErrNotExist)
	}
	return append([]byte(nil), data...), nil
}

func (d *Disk) record(o op) { d.ops = append(d.ops, o) }

func resize(old []byte, size int) []byte {
	next := make([]byte, size)
	copy(next, old)
	return next
}

func splice(old []byte, off int, data []byte) []byte {
	next := make([]byte, max(len(old), off+len(data)))
	copy(next, old)
	copy(next[off:], data)
	return next
}
