package pinger

import (
	"context"
	"net"
	"strings"
	"time"
)

// srvResolver abstracts DNS SRV lookups so address resolution is unit-testable
// without touching the network.
type srvResolver interface {
	LookupSRV(ctx context.Context, service, proto, name string) (cname string, addrs []*net.SRV, err error)
}

// netResolver delegates to the system resolver.
type netResolver struct{}

func (netResolver) LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error) {
	return net.DefaultResolver.LookupSRV(ctx, service, proto, name)
}

const srvLookupTimeout = 3 * time.Second

// resolveTarget resolves the Minecraft SRV record for host and returns the
// dialable target host and port. It follows the Minecraft client algorithm:
// choose the record with the lowest priority, breaking ties by highest weight.
// When no SRV record exists (or the lookup fails), it falls back to the literal
// host on the default port.
func resolveTarget(ctx context.Context, resolver srvResolver, host string) (string, int) {
	lookupCtx, cancel := context.WithTimeout(ctx, srvLookupTimeout)
	defer cancel()

	_, records, err := resolver.LookupSRV(lookupCtx, "minecraft", "tcp", host)
	if err != nil {
		return host, DefaultServer.Port
	}
	target := selectSRV(records)
	if target == nil {
		return host, DefaultServer.Port
	}
	return strings.TrimSuffix(target.Target, "."), int(target.Port)
}

// selectSRV picks the SRV record with the lowest priority, breaking ties by
// highest weight.
func selectSRV(records []*net.SRV) *net.SRV {
	if len(records) == 0 {
		return nil
	}
	best := records[0]
	for _, record := range records[1:] {
		switch {
		case record.Priority < best.Priority:
			best = record
		case record.Priority == best.Priority && record.Weight > best.Weight:
			best = record
		}
	}
	return best
}
