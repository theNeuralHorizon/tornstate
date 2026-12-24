package tornstate

import (
	"maps"
	"slices"
)

type pendingWrite struct {
	inode int
	off   int
	data  []byte
}

type dirChange struct {
	name  string
	from  string // empty when the change creates a file
	inode int
}

// history is what the drive knows at one instant: contents and names that are
// durable, plus changes that a crash may or may not keep.
type history struct {
	durable    map[int][]byte
	writes     []pendingWrite
	durableDir map[string]int
	dirChanges []dirChange
	acked      []string
}

func replay(base Files, ops []op) history {
	h := history{durable: map[int][]byte{}, durableDir: map[string]int{}}
	live := map[string]int{}
	nextInode := 0
	for _, name := range slices.Sorted(maps.Keys(base)) {
		h.durable[nextInode] = base[name]
		live[name] = nextInode
		nextInode++
	}
	h.durableDir = maps.Clone(live)
	for _, o := range ops {
		switch o.kind {
		case opWrite:
			id, ok := live[o.name]
			if !ok {
				id = nextInode
				nextInode++
				live[o.name] = id
				h.dirChanges = append(h.dirChanges, dirChange{name: o.name, inode: id})
			}
			h.writes = append(h.writes, pendingWrite{id, o.off, o.data})
		case opSync:
			h.sync(live[o.name])
		case opRename:
			id := live[o.name]
			delete(live, o.name)
			live[o.to] = id
			h.dirChanges = append(h.dirChanges, dirChange{name: o.to, from: o.name, inode: id})
		case opSyncDir:
			h.durableDir = maps.Clone(live)
			h.dirChanges = nil
		case opAck:
			h.acked = append(h.acked, o.name)
		}
	}
	return h
}

func (h *history) sync(inode int) {
	var rest []pendingWrite
	for _, w := range h.writes {
		if w.inode == inode {
			h.durable[inode] = splice(h.durable[inode], w.off, w.data)
		} else {
			rest = append(rest, w)
		}
	}
	h.writes = rest
}

// dirAfter returns the directory when only the first n pending changes survive.
func (h history) dirAfter(n int) map[string]int {
	dir := maps.Clone(h.durableDir)
	for _, c := range h.dirChanges[:n] {
		if c.from != "" {
			delete(dir, c.from)
		}
		dir[c.name] = c.inode
	}
	return dir
}
