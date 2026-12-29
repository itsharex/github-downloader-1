package catalog

import (
	"encoding/json"
	"errors"
	"testing"
)

const (
	listingTestID  = "96893f84-8b64-4537-aec9-70cef06f4ec2"
	listingPackage = "github:1441036567"
	listingMissing = "github:1511928763"
	listingTime    = "2026-12-29T00:34:25Z"
	listingTooLate = "2026-12-29T00:34:26Z"
	listingBadTime = "2026-12-29T00:34:25"
)

func TestListingIndexBindingAndDates(t *testing.T) {
	base := ListingIndex{ID: listingTestID, Snapshot: Digest(nil), Revision: one,
		Entries: []Listing{{ID: listingPackage, ListedAt: listingTime}}}
	c := Catalog{Source: Source{ID: base.ID}, Revision: base.Revision, Updated: listingTime, Packages: []Package{{ID: listingPackage}}}
	check := func(index ListingIndex, want error) {
		t.Helper()
		raw, err := json.Marshal(index)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ReadListings(raw, base.Snapshot, c)
		if !errors.Is(err, want) || want == nil && got[listingPackage] == zero {
			t.Fatal(got, err)
		}
	}
	check(base, nil)
	for _, mutate := range []func(*ListingIndex){
		func(i *ListingIndex) { i.ID = empty },
		func(i *ListingIndex) { i.Revision++ },
		func(i *ListingIndex) { i.Snapshot = empty },
	} {
		other := base
		mutate(&other)
		check(other, ErrChanged)
	}
	for _, rows := range [][]Listing{
		{base.Entries[zero], base.Entries[zero]},
		{{ID: listingPackage, ListedAt: listingBadTime}},
		{{ID: listingPackage, ListedAt: listingTooLate}},
		{base.Entries[zero], {ID: listingMissing, ListedAt: listingTooLate}},
		{{ID: listingMissing, ListedAt: listingTime}},
		{base.Entries[zero], {ID: empty, ListedAt: listingTime}},
	} {
		other := base
		other.Entries = rows
		check(other, ErrInvalid)
	}
}
