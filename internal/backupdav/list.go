package backupdav

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	listRequest = `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:"><D:prop><D:resourcetype/><D:getcontentlength/></D:prop></D:propfind>`
	maxDevices  = 128
	maxRecords  = 10000
	statusParts = 2
	codeIndex   = 1
	decimalBase = 10
	sizeBits    = 64
	unknownSize = -1
)

type listing struct {
	XMLName   xml.Name `xml:"DAV: multistatus"`
	Responses []struct {
		Href   string `xml:"DAV: href"`
		Status string `xml:"DAV: status"`
		Props  []struct {
			Status string `xml:"DAV: status"`
			Type   *struct {
				Collection *struct{} `xml:"DAV: collection"`
			} `xml:"DAV: prop>resourcetype"`
			Size string `xml:"DAV: prop>getcontentlength"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

type item struct {
	name   string
	folder bool
	size   int64
}

// Hrefs are untrusted. They may be absolute paths or full URIs. Extract one
// direct child and rebuild every request using only our configured origin.
// An empty name with ok=true identifies the requested collection itself.
func (c *Client) child(folder, href string) (string, bool) {
	u, err := url.Parse(href)
	if err != nil || !plainURL(u) {
		return empty, false
	}
	if u.Host != empty || u.IsAbs() {
		if u.Scheme != c.base.Scheme || !strings.EqualFold(u.Host, c.base.Host) {
			return empty, false
		}
	}
	name := strings.TrimSuffix(u.Path, slash)
	if u.Path != empty && name == strings.TrimSuffix(folder, slash) {
		return empty, true
	}
	if strings.HasPrefix(name, slash) {
		var found bool
		name, found = strings.CutPrefix(name, folder)
		if !found {
			return empty, false
		}
	}
	return name, name != empty && !strings.Contains(name, slash)
}

func listingStatus(status string) error {
	fields := strings.Fields(status)
	if len(fields) < statusParts {
		return ErrInvalid
	}
	code, err := strconv.Atoi(fields[codeIndex])
	if err != nil {
		return ErrInvalid
	}
	if code != http.StatusOK {
		return statusError(code)
	}
	return nil
}

func (c *Client) children(ctx context.Context, folder string, include func(string) bool) ([]item, error) {
	data, err := c.call(ctx, propfind, folder, noDestination, []byte(listRequest))
	if err != nil {
		return nil, err
	}
	var list listing
	if err := xml.Unmarshal(data, &list); err != nil {
		return nil, ErrInvalid
	}
	seen := make(map[string]bool)
	var result []item
	for _, response := range list.Responses {
		name, ok := c.child(folder, response.Href)
		if !ok || name != empty && include != nil && !include(name) {
			continue
		}
		if response.Status != empty {
			if err := listingStatus(response.Status); err != nil {
				return nil, err
			}
		}
		entry := item{name: name, size: unknownSize}
		typed := false
		var propertyErr error
		for _, prop := range response.Props {
			if err := listingStatus(prop.Status); err != nil {
				if prop.Type != nil {
					return nil, err
				}
				// A missing optional getcontentlength is normal on collections.
				propertyErr = err
				continue
			}
			if prop.Type != nil {
				entry.folder = prop.Type.Collection != nil
				typed = true
			}
			if prop.Size != empty {
				size, err := strconv.ParseInt(strings.TrimSpace(prop.Size), decimalBase, sizeBits)
				if err == nil && size >= noBytes {
					entry.size = size
				}
			}
		}
		if !typed && propertyErr != nil {
			return nil, propertyErr
		}
		if name == empty {
			continue
		}
		if !typed {
			return nil, ErrInvalid
		}
		if !seen[name] {
			result = append(result, entry)
			seen[name] = true
		}
	}
	return result, nil
}

func (c *Client) checkChild(ctx context.Context, path, name string, folder bool) error {
	entries, err := c.children(ctx, path, func(child string) bool { return child == name })
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.name == name && entry.folder == folder {
			return nil
		}
	}
	return ErrInvalid
}

func (c *Client) listDevice(ctx context.Context, id string) ([]Record, error) {
	entries, err := c.children(ctx, c.folder(id), filename.MatchString)
	if err != nil {
		return nil, err
	}
	var records []Record
	for _, entry := range entries {
		if entry.folder {
			continue
		}
		if r, ok := parseRecord(id, entry.name, entry.size); ok {
			records = append(records, r)
			if len(records) > maxRecords {
				return nil, ErrInvalid
			}
		}
	}
	return records, nil
}

func (c *Client) List(ctx context.Context) ([]Record, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	devices, err := c.children(ctx, c.root, func(name string) bool {
		id, ok := strings.CutPrefix(name, devicePrefix)
		return ok && deviceID.MatchString(id)
	})
	if err != nil {
		return nil, err
	}
	var records []Record
	var count int
	for _, entry := range devices {
		if !entry.folder {
			continue
		}
		count++
		if count > maxDevices {
			return nil, ErrInvalid
		}
		device, err := c.listDevice(ctx, strings.TrimPrefix(entry.name, devicePrefix))
		if err != nil {
			return nil, err
		}
		records = append(records, device...)
		if len(records) > maxRecords {
			return nil, ErrInvalid
		}
	}
	newestFirst(records)
	return records, nil
}
