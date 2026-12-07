package nomadx

import (
	"context"
	"errors"
	"io"
	"sort"
	"time"

	"github.com/hashicorp/nomad/api"
)

// Inspector reads what runs inside the jobs: allocations, their logs and
// resource usage, and opens commands in their tasks. Nomad forwards these
// requests to the client node, so Caravan only needs to reach the servers.
type Inspector interface {
	Allocation(ctx context.Context, namespace, id string) (*api.Allocation, error)
	JobAllocations(ctx context.Context, namespace, job string) ([]*api.Allocation, error)
	Logs(ctx context.Context, alloc *api.Allocation, task, logType string, follow bool, tail int64) (io.ReadCloser, error)
	Stats(ctx context.Context, alloc *api.Allocation) (*api.AllocResourceUsage, error)
	Exec(ctx context.Context, alloc *api.Allocation, task string, command []string, tty bool,
		stdin io.Reader, stdout, stderr io.Writer, size <-chan api.TerminalSize) (int, error)
}

var _ Inspector = (*Client)(nil)

// Allocation implements Inspector.
func (c *Client) Allocation(ctx context.Context, ns, id string) (*api.Allocation, error) {
	a, _, err := c.c.Allocations().Info(id, q(ctx, ns))
	if isNotFound(err) {
		return nil, ErrNotFound
	}
	return a, cleanError(err)
}

// maxAllocations bounds how many allocations of a job are read in detail:
// the newest ones, which are the ones people look at.
const maxAllocations = 30

// JobAllocations implements Inspector: the allocations of a job, newest
// first, with their task states, events and allocated ports.
func (c *Client) JobAllocations(ctx context.Context, ns, job string) ([]*api.Allocation, error) {
	stubs, _, err := c.c.Jobs().Allocations(job, true, q(ctx, ns))
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, cleanError(err)
	}
	sort.Slice(stubs, func(i, j int) bool { return stubs[i].CreateTime > stubs[j].CreateTime })
	if len(stubs) > maxAllocations {
		stubs = stubs[:maxAllocations]
	}
	out := make([]*api.Allocation, 0, len(stubs))
	for _, s := range stubs {
		a, _, err := c.c.Allocations().Info(s.ID, q(ctx, ns))
		if isNotFound(err) {
			continue // garbage collected meanwhile
		}
		if err != nil {
			return nil, cleanError(err)
		}
		out = append(out, a)
	}
	return out, nil
}

// Logs implements Inspector. With tail > 0, it starts that many bytes
// before the end of the log; otherwise at its start.
func (c *Client) Logs(ctx context.Context, alloc *api.Allocation, task, logType string, follow bool, tail int64) (io.ReadCloser, error) {
	origin, offset := "start", int64(0)
	if tail > 0 {
		origin, offset = "end", tail
	}
	cancel := make(chan struct{})
	frames, errs := c.c.AllocFS().Logs(alloc, follow, task, logType, origin, offset, cancel, q(ctx, alloc.Namespace))
	// Nomad reports a bad request (unknown task, no access) on the error
	// channel; wait briefly for it so it can be answered as an error.
	select {
	case err := <-errs:
		close(cancel)
		if err == nil {
			err = errors.New("the log stream closed")
		}
		return nil, cleanError(err)
	case f, ok := <-frames:
		ch := make(chan *api.StreamFrame, 10)
		if ok {
			ch <- f
		} else {
			close(ch)
		}
		if ok {
			go func() {
				defer close(ch)
				for f := range frames {
					select {
					case ch <- f:
					case <-cancel:
						return
					}
				}
			}()
		}
		return api.NewFrameReader(ch, errs, cancel), nil
	case <-time.After(5 * time.Second):
		// No output yet (a quiet task): stream whatever comes next.
		return api.NewFrameReader(frames, errs, cancel), nil
	case <-ctx.Done():
		close(cancel)
		return nil, ctx.Err()
	}
}

// Stats implements Inspector.
func (c *Client) Stats(ctx context.Context, alloc *api.Allocation) (*api.AllocResourceUsage, error) {
	s, err := c.c.Allocations().Stats(alloc, q(ctx, alloc.Namespace))
	return s, cleanError(err)
}

// Exec implements Inspector.
func (c *Client) Exec(ctx context.Context, alloc *api.Allocation, task string, command []string, tty bool,
	stdin io.Reader, stdout, stderr io.Writer, size <-chan api.TerminalSize) (int, error) {
	code, err := c.c.Allocations().Exec(ctx, alloc, task, tty, command, stdin, stdout, stderr, size, q(ctx, alloc.Namespace))
	return code, cleanError(err)
}
