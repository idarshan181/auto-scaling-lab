//go:build integration

package dockerpool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
)

// itestEnv creates a throwaway network and label value, and removes both at the end.
func itestEnv(t *testing.T) (*client.Client, string, string) {
	t.Helper()
	ctx := context.Background()
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(os.Getpid())
	netName, role := "autoscale-itest-"+suffix, "app-itest-"+suffix
	if _, err := cli.NetworkCreate(ctx, netName, network.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		list, _ := cli.ContainerList(ctx, container.ListOptions{All: true, Filters: filters.NewArgs(filters.Arg("label", "autoscale.role="+role))})
		for _, c := range list {
			_ = cli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})
		}
		_ = cli.NetworkRemove(ctx, netName)
	})
	return cli, netName, role
}

// Test 26: real Docker. Uses its own network and label value, never autoscale.role=app.
func TestPoolLifecycle(t *testing.T) {
	cli, netName, role := itestEnv(t)
	pool := New(cli, Config{Image: "autoscale-app:latest", Network: netName, Role: role, Capacity: 20})

	id, err := pool.Create("itest-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.WaitHealthy(id, 60*time.Second); err != nil {
		t.Fatal(err)
	}
	list, err := pool.List()
	if err != nil || len(list) != 1 || list[0].Name != "itest-1" || list[0].ID != id {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if out, err := pool.exec(id, "/app", "healthcheck"); err != nil {
		t.Fatalf("healthcheck exec: %v: %s", err, out)
	}
	if err := pool.Remove(id); err != nil {
		t.Fatal(err)
	}
	if list, err := pool.List(); err != nil || len(list) != 0 {
		t.Fatalf("after remove: %+v, %v", list, err)
	}
}

// Test 27: Apply lists only running containers, and nginx -t passes with a stopped one in the names.
func TestApplySkipsStoppedContainers(t *testing.T) {
	ctx := context.Background()
	cli, netName, role := itestEnv(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(t.TempDir(), "nginx.conf")
	nginxConf := "events {}\nhttp {\n    include /etc/nginx/upstream/upstream.conf;\n    server { listen 80; location / { proxy_pass http://backend; } }\n}\n"
	if err := os.WriteFile(conf, []byte(nginxConf), 0o644); err != nil {
		t.Fatal(err)
	}
	upPath := filepath.Join(dir, "upstream.conf")
	if err := os.WriteFile(upPath, []byte("upstream backend {\n    server itest-a:5000;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	nginxName := "autoscale-itest-nginx-" + role
	resp, err := cli.ContainerCreate(ctx,
		&container.Config{Image: "nginx:1.27-alpine"}, // no pool label: it is not an app
		&container.HostConfig{Binds: []string{dir + ":/etc/nginx/upstream", conf + ":/etc/nginx/nginx.conf:ro"}},
		&network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{netName: {}}},
		nil, nginxName)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true}) })
	pool := New(cli, Config{Image: "autoscale-app:latest", Network: netName, Role: role, Capacity: 20, Nginx: nginxName, UpstreamPath: upPath})

	var ids []string
	for _, n := range []string{"itest-a", "itest-b"} {
		id, err := pool.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := pool.WaitHealthy(ids[0], 60*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := cli.ContainerStop(ctx, ids[1], container.StopOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := pool.Apply([]string{"itest-a", "itest-b"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := os.ReadFile(upPath)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(got); !strings.Contains(s, "itest-a:5000") || strings.Contains(s, "itest-b") {
		t.Fatalf("upstream.conf:\n%s", s)
	}

	// The host cannot resolve container DNS, so ask the app from inside its own container.
	if out, err := pool.exec(ids[0], "/app", "healthcheck"); err != nil {
		t.Fatalf("healthcheck: %v: %s", err, out)
	}

	// Nothing running in the names: error, file untouched.
	if err := pool.Apply([]string{"itest-b"}); err == nil {
		t.Fatal("apply with only a stopped container succeeded")
	}
	if again, _ := os.ReadFile(upPath); string(again) != string(got) {
		t.Fatalf("file changed:\n%s", again)
	}

	// nginx not running (startup): Apply fails but keeps the new file, so nginx starts with it.
	if err := os.WriteFile(upPath, []byte("upstream backend {\n    server stale:5000;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	noNginx := New(cli, Config{Image: "autoscale-app:latest", Network: netName, Role: role, Capacity: 20, Nginx: nginxName + "-missing", UpstreamPath: upPath})
	if err := noNginx.Apply([]string{"itest-a"}); err == nil {
		t.Fatal("apply without nginx succeeded")
	}
	if s, _ := os.ReadFile(upPath); !strings.Contains(string(s), "itest-a:5000") || strings.Contains(string(s), "stale") {
		t.Fatalf("stale file restored without nginx:\n%s", s)
	}
}
