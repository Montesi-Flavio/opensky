package rpcapi

import (
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

func TestRegisterMatchesProtocolMethods(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := service.New(cfg, desktop.NewMockBridge())
	t.Cleanup(func() { _ = svc.Shutdown(time.Second) })

	srv := rpc.NewServer(strings.NewReader(""), io.Discard)
	Register(srv, svc)

	var want []string
	for _, method := range protocol.Methods {
		want = append(want, string(method.Name))
	}
	sort.Strings(want)
	got := srv.Methods()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("registered methods = %v, protocol = %v", got, want)
	}
}
