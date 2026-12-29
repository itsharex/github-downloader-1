package catalog

import (
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

// ListingIndex is separate from the strict v1 manifest so older clients can
// still install the same catalog. Entries include temporarily delisted IDs.
type ListingIndex struct {
	ID       string    `json:"catalog_id"`
	Revision int32     `json:"revision"`
	Snapshot string    `json:"snapshot_hash"`
	Entries  []Listing `json:"entries"`
}

type Listing struct {
	ID       string `json:"package_id"`
	ListedAt string `json:"listed_at"`
}

func ReadListings(data []byte, snapshot string, c Catalog) (map[string]int64, error) {
	var index ListingIndex
	if len(data) > network.CatalogMetadataLimit || decode(data, &index) != nil {
		return nil, ErrInvalid
	}
	if index.ID != c.ID || index.Snapshot != snapshot || index.Revision != c.Revision {
		return nil, ErrChanged
	}
	updated, err := time.Parse(time.RFC3339, c.Updated)
	if err != nil {
		return nil, ErrInvalid
	}
	dates := make(map[string]int64, len(index.Entries))
	for _, row := range index.Entries {
		repo, ok := strings.CutPrefix(row.ID, Prefix)
		stamp, err := time.Parse(time.RFC3339, row.ListedAt)
		if !ok || number(repo) == zero || dates[row.ID] != zero || err != nil ||
			stamp.Unix() <= zero || stamp.After(updated) || stamp.Format(time.RFC3339) != row.ListedAt || !strings.HasSuffix(row.ListedAt, utcSuffix) {
			return nil, ErrInvalid
		}
		dates[row.ID] = stamp.Unix()
	}
	for _, p := range c.Packages {
		if dates[p.ID] == zero {
			return nil, ErrInvalid
		}
	}
	return dates, nil
}
