package backupdav

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Record struct {
	DeviceID, DeviceName, Name string
	Created                    time.Time
	Manual                     bool
	Size                       int64
}

type backupKind string

const (
	devicePrefix               = "desktop-"
	snapshotLayout             = "20060102T150405.000000000Z"
	manualKind      backupKind = "manual"
	autoKind        backupKind = "auto"
	separator                  = "-"
	extension                  = ".gtbak"
	tempExtension              = ".tmp"
	probePrefix                = "probe-"
	probeExtension             = ".check"
	nonceSize                  = 16
	minKeep                    = 1
	sameTime                   = 0
	filenamePattern            = `^([0-9]{8}T[0-9]{6}\.[0-9]{9}Z)-(manual|auto)-[0-9a-f]{32}-([A-Za-z0-9_-]{1,86})\.gtbak$`
	timeGroup                  = 1
	kindGroup                  = 2
	deviceNameGroup            = 3
)

var filename = regexp.MustCompile(filenamePattern)

func (c *Client) folder(device string) string {
	return c.root + devicePrefix + device + slash
}

func nonce() string {
	var id [nonceSize]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (c *Client) record(now time.Time, manual bool, size int64) Record {
	kind := autoKind
	if manual {
		kind = manualKind
	}
	label := c.cfg.DeviceName
	if label == empty {
		label = c.cfg.DeviceID
	}
	name := now.UTC().Format(snapshotLayout) + separator + string(kind) + separator +
		nonce() + separator + base64.RawURLEncoding.EncodeToString([]byte(label)) + extension
	return Record{DeviceID: c.cfg.DeviceID, DeviceName: label, Name: name,
		Created: now.UTC(), Manual: manual, Size: size}
}

func parseRecord(id, name string, size int64) (Record, bool) {
	match := filename.FindStringSubmatch(name)
	if match == nil || !deviceID.MatchString(id) {
		return Record{}, false
	}
	created, err := time.Parse(snapshotLayout, match[timeGroup])
	if err != nil {
		return Record{}, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(match[deviceNameGroup])
	if err != nil || len(raw) > maxDeviceName || !safeText(string(raw)) {
		return Record{}, false
	}
	return Record{DeviceID: id, DeviceName: string(raw), Name: name,
		Created: created, Manual: backupKind(match[kindGroup]) == manualKind, Size: size}, true
}

func (c *Client) verify(ctx context.Context, path string, data []byte) error {
	received, err := c.call(ctx, http.MethodGet, path, noDestination, nil)
	if err != nil {
		return err
	}
	if !bytes.Equal(received, data) {
		return ErrInvalid
	}
	return nil
}

func (c *Client) remove(ctx context.Context, path string) error {
	_, err := c.call(ctx, http.MethodDelete, path, noDestination, nil)
	return err
}

// Only a verified temporary object can be promoted. Never publish a partially
// uploaded snapshot via the normal listing, even if temporary cleanup fails.
func (c *Client) publish(ctx context.Context, name string, data []byte) error {
	if err := c.ensureFolder(ctx); err != nil {
		return err
	}
	final := c.folder(c.cfg.DeviceID) + name
	tmp := final + tempExtension
	if _, err := c.call(ctx, http.MethodPut, tmp, noDestination, data); err != nil {
		return err
	}
	if err := c.verify(ctx, tmp, data); err != nil {
		return errors.Join(err, c.remove(ctx, tmp))
	}
	if _, err := c.call(ctx, move, tmp, final, nil); err != nil {
		return errors.Join(err, c.remove(ctx, tmp))
	}
	// A success response alone is insufficient to authorize pruning.
	if err := c.verify(ctx, final, data); err != nil {
		return errors.Join(err, c.remove(ctx, final))
	}
	return nil
}

// Test performs the same operations as backup using a non-snapshot name.
func (c *Client) Test(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	name := probePrefix + nonce() + probeExtension
	if err := c.publish(ctx, name, []byte(name)); err != nil {
		return err
	}
	// An account may be permitted to read known URLs but not enumerate
	// collections. Check that the history UI can actually discover this probe.
	dir := c.folder(c.cfg.DeviceID)
	err := c.checkChild(ctx, c.root, devicePrefix+c.cfg.DeviceID, true)
	if err == nil {
		err = c.checkChild(ctx, dir, name, false)
	}
	return errors.Join(err, c.remove(ctx, dir+name))
}

func (c *Client) Upload(ctx context.Context, data []byte, manual bool, now time.Time) (Record, error) {
	if len(data) == noBytes || len(data) > MaxSize {
		return Record{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	r := c.record(now, manual, int64(len(data)))
	if err := c.publish(ctx, r.Name, data); err != nil {
		return Record{}, err
	}
	return r, nil
}

func (c *Client) Download(ctx context.Context, r Record) ([]byte, error) {
	if _, ok := parseRecord(r.DeviceID, r.Name, r.Size); !ok {
		return nil, ErrInvalid
	}
	return c.call(ctx, http.MethodGet, c.folder(r.DeviceID)+r.Name, noDestination, nil)
}

func (c *Client) Delete(ctx context.Context, r Record) error {
	if _, ok := parseRecord(r.DeviceID, r.Name, r.Size); !ok {
		return ErrInvalid
	}
	return c.remove(ctx, c.folder(r.DeviceID)+r.Name)
}

func newestFirst(records []Record) {
	slices.SortFunc(records, func(a, b Record) int {
		if byDate := b.Created.Compare(a.Created); byDate != sameTime {
			return byDate
		}
		return strings.Compare(b.Name, a.Name)
	})
}

// Prune never enumerates a different device's backups. Only automatic
// snapshots count toward retention. Manual backups require explicit deletion.
func (c *Client) Prune(ctx context.Context, keep int, uploaded Record) error {
	if keep < minKeep || uploaded.DeviceID != c.cfg.DeviceID {
		return ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	records, err := c.listDevice(ctx, c.cfg.DeviceID)
	if err != nil {
		return err
	}
	// Reserve a slot for the verified upload even after a clock rollback.
	// Do not delete history based on a listing missing the new snapshot.
	if !uploaded.Manual {
		if !slices.ContainsFunc(records, func(r Record) bool {
			return r.Name == uploaded.Name && (r.Size == unknownSize || r.Size == uploaded.Size)
		}) {
			return ErrInvalid
		}
		keep--
	}
	newestFirst(records)
	for _, r := range records {
		if r.Manual || r.Name == uploaded.Name || r.Size == noBytes || r.Size > MaxSize {
			continue
		}
		if keep >= minKeep {
			keep--
			continue
		}
		if err := c.Delete(ctx, r); err != nil {
			return err
		}
	}
	return nil
}
