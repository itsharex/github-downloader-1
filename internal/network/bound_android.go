package network

/*
#cgo LDFLAGS: -landroid
#include <android/multinetwork.h>
#include <stdlib.h>
#include <netdb.h>
#include <arpa/inet.h>

static int resolve_bound(net_handle_t handle, const char *host, int family, struct addrinfo **out) {
    struct addrinfo hints = {0};
    hints.ai_family = family;
    hints.ai_socktype = SOCK_STREAM;
    return android_getaddrinfofornetwork(handle, host, NULL, &hints, out);
}
static const char *address_of(struct addrinfo *a, char *buf) {
    if (a->ai_family == AF_INET)
        return inet_ntop(AF_INET, &((struct sockaddr_in *)a->ai_addr)->sin_addr, buf, INET6_ADDRSTRLEN);
    if (a->ai_family == AF_INET6)
        return inet_ntop(AF_INET6, &((struct sockaddr_in6 *)a->ai_addr)->sin6_addr, buf, INET6_ADDRSTRLEN);
    return NULL;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"syscall"
	"time"
	"unsafe"

	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	invalidHandle     = 0
	fingerprintFormat = "android/%d/%d"
	bindRecord        = "M0.2 bind network=%s result=%v"
	dnsRecord         = "M0.2 dns network=%s host=%s"
)

// NewBound isolates DNS, route scores and connection pools for one Android
// network and capability epoch. A zero handle would silently use the default.
func NewBound(ctx context.Context, db *store.Store, handle, epoch int64) (*Service, error) {
	if handle == invalidHandle {
		return nil, ErrBinding
	}
	hosts, err := NewHosts(ctx, db)
	if err != nil {
		return nil, err
	}
	s := New(hosts, false)
	s.boundKey = fmt.Sprintf(fingerprintFormat, handle, epoch)
	d := net.Dialer{Timeout: dialSeconds * time.Second, KeepAlive: keepAliveSeconds * time.Second}
	d.ControlContext = func(ctx context.Context, _, _ string, raw syscall.RawConn) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var failure error
		err := raw.Control(func(fd uintptr) {
			if rc, e := C.android_setsocknetwork(C.net_handle_t(handle), C.int(fd)); rc != 0 {
				failure = errors.Join(ErrBinding, e)
			}
		})
		if err != nil {
			return err
		}
		log.Printf(bindRecord, s.boundKey, failure)
		return failure
	}
	s.dialSocket = d.DialContext
	s.lookup = func(ctx context.Context, family, host string) ([]netip.Addr, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		log.Printf(dnsRecord, s.boundKey, host)
		return boundLookup(ctx, handle, family, host)
	}
	s.bindMappingClient()
	return s, nil
}

func boundLookup(ctx context.Context, handle int64, family, host string) ([]netip.Addr, error) {
	name := C.CString(host)
	defer C.free(unsafe.Pointer(name))
	af := C.int(C.AF_UNSPEC)
	if family == ipv4Network {
		af = C.AF_INET
	}
	var result *C.struct_addrinfo
	if rc := C.resolve_bound(C.net_handle_t(handle), name, af, &result); rc != 0 {
		return nil, &net.DNSError{Err: C.GoString(C.gai_strerror(rc)), Name: host}
	}
	defer C.freeaddrinfo(result)
	var ips []netip.Addr
	var buf [C.INET6_ADDRSTRLEN]C.char
	for a := result; a != nil; a = a.ai_next {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ptr := C.address_of(a, &buf[firstIndex]); ptr != nil {
			ip, err := netip.ParseAddr(C.GoString(ptr))
			if err != nil {
				return nil, err
			}
			ips = append(ips, ip.Unmap())
		}
	}
	return ips, ctx.Err()
}
