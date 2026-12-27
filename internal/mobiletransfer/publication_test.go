//go:build darwin || linux

package mobiletransfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/sys/unix"
)

const (
	testPendingFile = "pending.apk"
	testMediaURI    = "content://media/external_primary/downloads/17"
	testFileMode    = 0600
	testFreeSpace   = 1 << 30
	otherNetwork    = 103
)

// Resume from a complete checkpoint. Drop the route during verification and
// switch again before publication. Both phases must finish without a new grant.
func TestNetworkChangeDuringLocalPublication(t *testing.T) {
	checkCompleteCheckpoint(t, true)
}

func TestCompleteCheckpointOfflineAfterProcessDeath(t *testing.T) {
	checkCompleteCheckpoint(t, false)
}

func checkCompleteCheckpoint(t *testing.T, pending bool) {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	db, err := store.Open(filepath.Join(dir, testDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine, err := downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, testSize)
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	selection := downloader.Selection{Name: assetName, Resource: downloader.Resource{URL: assetURL, Size: testSize, SHA256: digest}}
	task, err := engine.EnqueueForGrant(ctx, selection, dir, downloader.Publication{})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(task.TempPath, data, testFileMode); err != nil {
		t.Fatal(err)
	}
	task.Committed, task.PrefixSHA256, task.State = testSize, digest, downloader.StateDownloading
	if err = db.SaveTask(ctx, task.ID, task); err != nil {
		t.Fatal(err)
	}
	engine, err = downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, testPendingFile)
	row := downloader.MediaEntry{URI: testMediaURI, Pending: true}
	releases := unset
	media := func(op downloader.MediaAction, m downloader.Publication) (downloader.MediaEntry, error) {
		switch op {
		case downloader.MediaRead, downloader.MediaWrite:
			flags := unix.O_RDONLY
			if op == downloader.MediaWrite {
				flags = unix.O_CREAT | unix.O_TRUNC | unix.O_RDWR
			}
			fd, err := unix.Open(path, flags, testFileMode)
			return downloader.MediaEntry{FD: fd, Available: testFreeSpace}, err
		case downloader.MediaRename:
			row.Name = m.OriginalName
		case downloader.MediaRelease:
			releases++
			row.Pending = false
		}
		return row, nil
	}
	posted, ack := make(chan func()), make(chan struct{})
	post := func(f func()) { posted <- f; <-ack }
	var startup Startup
	var ticket Ticket
	if pending {
		ticket = Ticket{ID: task.ID, Job: initialJob + oneTicket, Generation: task.Generation, Issued: firstEpoch}
		startup.Pending = []int{ticket.Job}
		if err := db.Put(ctx, stateKey, ledger{Last: ticket.Job, Jobs: map[string]Ticket{task.ID: ticket}}); err != nil {
			t.Fatal(err)
		}
	}
	var current downloader.Task
	var stage Action
	c, err := Open(ctx, db, engine, dir, startup, media, func(e Event) error {
		if e.Action == Schedule {
			t.Fatal(e)
		}
		return nil
	}, post, func(t downloader.Task, _ Ticket, a Action) { current, stage = t, a })
	if err != nil {
		t.Fatal(err)
	}
	binds := unset
	c.Configure(func(context.Context, *store.Store, int64, int64) (*network.Service, error) {
		binds++
		return network.New(nil, true), nil
	}, nil)
	if !pending {
		if err = c.Resume(ctx, current, true, false); err != nil {
			t.Fatal(err)
		}
	}
	grant := Event{Action: Grant, Ticket: ticket}
	change := func(link Link) {
		t.Helper()
		grant.Epoch++
		grant.Assigned, grant.Default = link, link
		if err := c.Handle(grant); err != nil {
			t.Fatal(err)
		}
	}
	wantBinds := unset
	if pending {
		wantBinds = oneTicket
		change(Link{Handle: firstNetwork, WiFi: true, Usable: true})
	}
	var offline, switched bool
	for c.workers[task.ID] != nil {
		(<-posted)()
		switch {
		case !offline && current.State == downloader.StateVerifying:
			offline = true
			change(Link{})
		case !switched && current.State == downloader.StateFinalizing:
			switched = true
			change(Link{Handle: otherNetwork, WiFi: true, Usable: true})
		}
		ack <- struct{}{}
	}
	if !offline || !switched || binds != wantBinds || stage != Finish || current.State != downloader.StateCompleted || current.FinalSHA256 != digest || releases != oneTicket || row.Pending {
		t.Fatal(offline, switched, binds, stage, current, releases, row)
	}
}
