package mcapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Seagate/seagate-exos-x-api-go/v2/pkg/common"
)

// loginServer answers every login with its own session key.
func loginServer(t *testing.T) *httptest.Server {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status":[{"response-type":"Success","response-type-numeric":0,"response":"key%d"}]}`, n.Add(1))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Regression: common.Login kept the client in a package variable, so concurrent
// logins shared one and crashed the driver with "concurrent map read and map write".
func TestConcurrentLoginsDoNotShareAClient(t *testing.T) {
	addr := common.GetAddress(loginServer(t).URL)
	var wg sync.WaitGroup
	var keys sync.Map
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := common.Login(context.Background(), &common.Config{MCIpAddress: addr, MCProtocol: "http"})
			if err != nil {
				t.Error(err)
				return
			}
			if _, dup := keys.LoadOrStore(c.GetConfig().DefaultHeader["sessionKey"], true); dup {
				t.Error("two logins returned the same session")
			}
		}()
	}
	wg.Wait()
}

// The CSI driver shares one Client and logs in on every call.
func TestConcurrentClientLogin(t *testing.T) {
	url := loginServer(t).URL
	c := NewClient()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.StoreCredentials([]string{url, url}, "", "user", "password")
			if err := c.Login(context.Background()); err != nil {
				t.Error(err)
			}
			if err := c.MarkCurrentControllerDown(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if c.SessionKey == "" {
		t.Error("no session after login")
	}
}

func TestConcurrentSystemInfo(t *testing.T) {
	defer func(old common.SystemsData) { systems = old }(systems)
	systems = common.SystemsData{}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			storeSystem(&common.SystemInfo{URL: "a"})
			if _, err := GetSystem("a"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(systems.Systems) != 1 {
		t.Errorf("%d entries for one array, want 1", len(systems.Systems))
	}
}
