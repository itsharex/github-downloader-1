package catalog

import (
	"context"
	"encoding/hex"
	"sync"
)

const (
	iconIndexVersion = 1
	minIconParts     = 2
	iconWorkers      = 3
)

type iconIndex struct {
	Version  int      `json:"version"`
	ID       string   `json:"catalog_id"`
	Snapshot string   `json:"snapshot_hash"`
	Size     int      `json:"size"`
	SHA      string   `json:"sha256"`
	Parts    []string `json:"parts"`
}

func readIconIndex(data []byte, id, snapshot string) (iconIndex, error) {
	var index iconIndex
	if len(data) > IconPartBytes || decode(data, &index) != nil ||
		index.Version != iconIndexVersion || index.ID != id || index.Snapshot != snapshot ||
		index.Size <= IconPartBytes || index.Size > MaxIconsBytes ||
		len(index.Parts) < minIconParts || len(index.Parts) != (index.Size-one)/IconPartBytes+one {
		return iconIndex{}, ErrInvalid
	}
	for _, sha := range append(index.Parts, index.SHA) {
		if len(sha) != maxDigest {
			return iconIndex{}, ErrInvalid
		}
		if _, err := hex.DecodeString(sha); err != nil {
			return iconIndex{}, ErrInvalid
		}
	}
	return index, nil
}

func (index iconIndex) verify(pack []byte) error {
	if len(pack) != index.Size || Digest(pack) != index.SHA {
		return ErrChanged
	}
	return nil
}

// VerifyIconPack checks an already assembled pack against its authenticated
// partition index without reading the individual parts again.
func VerifyIconPack(data []byte, id, snapshot string, pack []byte) error {
	index, err := readIconIndex(data, id, snapshot)
	if err != nil {
		return err
	}
	return index.verify(pack)
}

// JoinIconParts accepts only the canonical partition of one snapshot. Every
// part except the last has a fixed length, including for multibyte JSON.
func JoinIconParts(ctx context.Context, data []byte, id, snapshot string, cached []byte, read func(context.Context, int, string) ([]byte, error)) ([]byte, error) {
	index, err := readIconIndex(data, id, snapshot)
	if err != nil {
		return nil, err
	}
	// Workers own disjoint ranges. A failed part cancels the remaining reads
	// and no bytes are published until the complete digest matches.
	result := make([]byte, index.Size)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	slots := make(chan struct{}, iconWorkers)
	for n, hash := range index.Parts {
		start := n * IconPartBytes
		end := min(start+IconPartBytes, index.Size)
		if end <= len(cached) && Digest(cached[start:end]) == hash {
			copy(result[start:end], cached[start:end])
			continue
		}
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			part, err := read(ctx, n, hash)
			if err != nil {
				cancel(err)
				return
			}
			if len(part) != end-start || Digest(part) != hash {
				cancel(ErrChanged)
				return
			}
			copy(result[start:end], part)
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	if err := index.verify(result); err != nil {
		return nil, err
	}
	return result, nil
}
