// Package dockerpool is the real Runtime, Balancer and StatsFetcher: Docker SDK plus HTTP.
package dockerpool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"

	"autoscalelab/internal/scaler"
	"autoscalelab/internal/upstream"
)

type Config struct {
	Image, Network string
	Role           string // value of the autoscale.role label; "app" in production, distinct in tests
	Capacity       int
	Nginx          string // nginx container name
	UpstreamPath   string
}

type Pool struct {
	cli *client.Client
	cfg Config
}

func New(cli *client.Client, cfg Config) *Pool { return &Pool{cli: cli, cfg: cfg} }

// List returns every container with our label, running or not: a stopped one stays in the
// pool as "unreachable" instead of silently vanishing.
func (p *Pool) List() ([]scaler.Instance, error) { return p.list(true) }

func (p *Pool) list(all bool) ([]scaler.Instance, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, err := p.cli.ContainerList(ctx, container.ListOptions{
		All: all, Filters: filters.NewArgs(filters.Arg("label", "autoscale.role="+p.cfg.Role)),
	})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	out := make([]scaler.Instance, len(cs))
	for i, c := range cs {
		out[i] = scaler.Instance{Name: strings.TrimPrefix(c.Names[0], "/"), ID: c.ID}
	}
	return out, nil
}

// Create starts a container named name; on the network its name is its DNS name.
func (p *Pool) Create(name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := p.cli.ContainerCreate(ctx,
		&container.Config{
			Image:  p.cfg.Image,
			Labels: map[string]string{"autoscale.role": p.cfg.Role},
			Env:    []string{"INSTANCE_NAME=" + name, "CAPACITY_PER_MINUTE=" + strconv.Itoa(p.cfg.Capacity)},
		},
		&container.HostConfig{},
		&network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{p.cfg.Network: {}}},
		nil, name)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", name, err)
	}
	if err := p.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		_ = p.cli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true})
		return "", fmt.Errorf("start %s: %w", name, err)
	}
	return resp.ID, nil
}

// WaitHealthy polls the image's HEALTHCHECK result every second.
func (p *Pool) WaitHealthy(id string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		info, err := p.cli.ContainerInspect(ctx, id)
		cancel()
		if err != nil {
			return fmt.Errorf("inspect %s: %w", id, err)
		}
		if !info.State.Running {
			return fmt.Errorf("container exited with code %d", info.State.ExitCode)
		}
		if info.State.Health != nil && info.State.Health.Status == container.Healthy {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("not healthy after %s", timeout)
		}
		time.Sleep(time.Second)
	}
}

func (p *Pool) Remove(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	stop := 10 // seconds
	if err := p.cli.ContainerStop(ctx, id, container.StopOptions{Timeout: &stop}); err != nil {
		return fmt.Errorf("stop %s: %w", id, err)
	}
	if err := p.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true}); err != nil {
		return fmt.Errorf("remove %s: %w", id, err)
	}
	return nil
}

// Apply writes upstream.conf, checks it with nginx -t, then reloads nginx. Only running
// containers are written: Docker DNS cannot resolve a stopped one, so nginx -t would fail.
// If the check or reload fails, the previous file is put back.
func (p *Pool) Apply(names []string) error {
	running, err := p.list(false)
	if err != nil {
		return err
	}
	up := map[string]bool{}
	for _, in := range running {
		up[in.Name] = true
	}
	var keep []string
	for _, n := range names {
		if up[n] {
			keep = append(keep, n)
		}
	}
	if len(keep) == 0 { // an empty upstream block fails nginx -t
		return fmt.Errorf("apply: none of %v is running", names)
	}
	old, rerr := os.ReadFile(p.cfg.UpstreamPath)
	if err := upstream.Write(p.cfg.UpstreamPath, keep); err != nil {
		return err
	}
	restore := func() {
		if rerr == nil {
			_ = upstream.WriteBytes(p.cfg.UpstreamPath, old)
		}
	}
	// Restore only when nginx ran and rejected the file. When the exec cannot run at all
	// (nginx not started yet, at startup), the new file is the truth and nginx reads it on start.
	if out, err := p.exec(p.cfg.Nginx, "nginx", "-t"); err != nil {
		if errors.Is(err, errExitCode) {
			restore()
		}
		return fmt.Errorf("nginx -t: %w: %s", err, out)
	}
	if out, err := p.exec(p.cfg.Nginx, "nginx", "-s", "reload"); err != nil {
		if errors.Is(err, errExitCode) {
			restore()
		}
		return fmt.Errorf("nginx -s reload: %w: %s", err, out)
	}
	return nil
}

// errExitCode marks an exec that ran and failed, as opposed to one that could not run.
var errExitCode = errors.New("exit code")

// exec runs cmd in the container and returns its output; a non-zero exit code is an error.
func (p *Pool) exec(ctr string, cmd ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	created, err := p.cli.ContainerExecCreate(ctx, ctr, container.ExecOptions{Cmd: cmd, AttachStdout: true, AttachStderr: true})
	if err != nil {
		return "", fmt.Errorf("exec create in %s: %w", ctr, err)
	}
	att, err := p.cli.ContainerExecAttach(ctx, created.ID, container.ExecAttachOptions{})
	if err != nil {
		return "", fmt.Errorf("exec attach in %s: %w", ctr, err)
	}
	defer att.Close()
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &out, att.Reader); err != nil { // returns at EOF, when the command ends
		return out.String(), fmt.Errorf("exec read in %s: %w", ctr, err)
	}
	// After EOF, inspect can still say Running=true with exit code 0: wait until it is false.
	for {
		info, err := p.cli.ContainerExecInspect(ctx, created.ID)
		if err != nil {
			return out.String(), fmt.Errorf("exec inspect in %s: %w", ctr, err)
		}
		if !info.Running {
			if info.ExitCode != 0 {
				return strings.TrimSpace(out.String()), fmt.Errorf("%w %d", errExitCode, info.ExitCode)
			}
			return out.String(), nil
		}
		select {
		case <-ctx.Done():
			return out.String(), fmt.Errorf("exec in %s: %w", ctr, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// HTTPStats fetches GET http://<name>:5000/stats.
type HTTPStats struct{ client http.Client }

func NewHTTPStats() *HTTPStats { return &HTTPStats{http.Client{Timeout: 3 * time.Second}} }

func (h *HTTPStats) Fetch(name string) (scaler.Stats, error) {
	resp, err := h.client.Get("http://" + name + ":" + strconv.Itoa(upstream.AppPort) + "/stats")
	if err != nil {
		return scaler.Stats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return scaler.Stats{}, fmt.Errorf("stats: HTTP %d", resp.StatusCode)
	}
	var s struct {
		Requests    int     `json:"requests_last_60s"`
		Capacity    int     `json:"capacity"`
		Utilization float64 `json:"utilization_percent"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return scaler.Stats{}, err
	}
	return scaler.Stats{Requests: s.Requests, Capacity: s.Capacity, Utilization: s.Utilization}, nil
}
