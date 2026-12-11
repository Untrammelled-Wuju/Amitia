package agent

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/u-ai/backend/internal/devicemesh/lan"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

const pinnedTLSWSOrigin = "http://localhost:15178"

const pinnedTLSDeviceSecret = "device-secret"

const pinnedTLSWSCoreID = "core-pinned-tls-ws-e2e"

const pinnedTLSWSProviderPrefix = "/internal/device-mesh/provider"

const pinnedTLSWSSessionPath = "/api/device-mesh/v1/business/realtime/session"

type pinnedTLSWSObservation struct {
	requests      int
	authorization string
	token         string
	localToken    string
	origin        string
	path          string
	ticket        string
	deviceID      string
	spaceID       string
	runtimeID     string
}

type pinnedTLSWSRecord struct {
	mu            sync.Mutex
	requests      int
	authorization string
	token         string
	localToken    string
	origin        string
	path          string
	ticket        string
	deviceID      string
	spaceID       string
	runtimeID     string
}

func (r *pinnedTLSWSRecord) observe(request *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests++
	r.authorization = request.Header.Get("Authorization")
	r.token = request.URL.Query().Get("token")
	r.localToken = request.Header.Get("X-Amitia-Local-Token")
	r.origin = request.Header.Get("Origin")
	r.path = request.URL.Path
	r.ticket = request.URL.Query().Get("ticket")
	r.deviceID = request.Header.Get("X-Amitia-Device-ID")
	r.spaceID = request.Header.Get("X-Amitia-Space-ID")
	r.runtimeID = request.Header.Get("X-Amitia-Runtime-ID")
}

func (r *pinnedTLSWSRecord) snapshot() pinnedTLSWSObservation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return pinnedTLSWSObservation{
		requests:      r.requests,
		authorization: r.authorization,
		token:         r.token,
		localToken:    r.localToken,
		origin:        r.origin,
		path:          r.path,
		ticket:        r.ticket,
		deviceID:      r.deviceID,
		spaceID:       r.spaceID,
		runtimeID:     r.runtimeID,
	}
}

func pinnedTLSUsableAddress(t *testing.T) net.IP {
	t.Helper()
	candidates := []net.IP{}
	if addresses, err := lan.PrivateAddresses(); err == nil {
		candidates = append(candidates, addresses...)
	}
	if len(candidates) == 0 {
		interfaces, err := net.Interfaces()
		if err != nil {
			t.Fatalf("读取本机网络接口失败: %v", err)
		}
		seen := map[string]bool{}
		for _, iface := range interfaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addresses, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, address := range addresses {
				ip, _, err := net.ParseCIDR(address.String())
				if err != nil || ip.To4() == nil || !ip.IsPrivate() || ip.IsLoopback() {
					continue
				}
				v4 := ip.To4()
				if !seen[v4.String()] {
					seen[v4.String()] = true
					candidates = append(candidates, v4)
				}
			}
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].String() < candidates[j].String() })
	probeFingerprint := strings.Repeat("00", sha256.Size)
	for _, candidate := range candidates {
		listener, err := net.Listen("tcp", net.JoinHostPort(candidate.String(), "0"))
		if err != nil {
			continue
		}
		if err := listener.Close(); err != nil {
			continue
		}
		if _, err := lan.PinnedTLS(lan.Endpoint{URL: "https://" + candidate.String() + ":443", Fingerprint: probeFingerprint, CoreID: "probe"}); err != nil {
			continue
		}
		return candidate
	}
	t.Skipf("本机没有可绑定的 RFC1918 私网地址，无法在真实 pinned-TLS 约束下运行")
	return nil
}

func startPinnedTLSUpstream(t *testing.T, address net.IP, certificate tls.Certificate, origin string, secret string) (*httptest.Server, *pinnedTLSWSRecord) {
	t.Helper()
	record := &pinnedTLSWSRecord{}
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == origin }}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		record.observe(request)
		if request.Header.Get("Authorization") != "AmitiaDevice "+secret {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		if request.URL.Query().Get("token") != "" || request.Header.Get("X-Amitia-Local-Token") != "" {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		connection, err := upgrader.Upgrade(writer, request, nil)
		if err != nil {
			return
		}
		defer connection.Close()
		if err := connection.WriteMessage(websocket.TextMessage, []byte("connected")); err != nil {
			return
		}
		_, _, _ = connection.ReadMessage()
	}))
	if err := server.Listener.Close(); err != nil {
		t.Fatalf("关闭 httptest 默认监听失败: %v", err)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(address.String(), "0"))
	if err != nil {
		t.Fatalf("绑定私网地址 %s 失败: %v", address, err)
	}
	server.Listener = listener
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, record
}

func pinnedTLSCredential(cloudBaseURL, fingerprint string, spaceID runtimeidentity.SpaceID) *StoredCredential {
	return &StoredCredential{
		CloudBaseUrl: cloudBaseURL,
		CredentialID: "cred_" + uuid.NewString(),
		Credential:   pinnedTLSDeviceSecret,
		SpaceID:      spaceID,
		DeviceID:     "dev_pinned_tls_ws",
		RuntimeID:    "rt_pinned_tls_ws",
		ExpiresAt:    time.Now().Add(time.Hour),
		Protocol:     "wss",
		Fingerprint:  fingerprint,
	}
}

func startPinnedProviderProxy(t *testing.T, credential *StoredCredential) *httptest.Server {
	t.Helper()
	handler := NewLocalHandler(t.TempDir(), runtimeidentity.PlatformDarwin)
	if err := handler.credStore.SaveCredential(credential); err != nil {
		t.Fatalf("保存凭证失败: %v", err)
	}
	router := gin.New()
	handler.RegisterRoutes(router, func(c *gin.Context) { c.Next() })
	source := httptest.NewServer(router)
	t.Cleanup(source.Close)
	t.Cleanup(handler.pauseProvider)
	return source
}

func dialPinnedProviderWebSocket(t *testing.T, sourceURL string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	dialer := &websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	url := strings.Replace(sourceURL, "http://", "ws://", 1) + pinnedTLSWSProviderPrefix + pinnedTLSWSSessionPath + "?ticket=one-use&token=local-secret"
	headers := make(http.Header)
	headers.Set("Origin", pinnedTLSWSOrigin)
	headers.Set("X-Amitia-Local-Token", "local-secret")
	return dialer.Dial(url, headers)
}

func TestProviderProxyPinnedTLSWebSocketEndToEnd(t *testing.T) {
	address := pinnedTLSUsableAddress(t)
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate, fingerprint, err := lan.Certificate(privateKey, pinnedTLSWSCoreID, []net.IP{address}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	upstream, record := startPinnedTLSUpstream(t, address, certificate, pinnedTLSWSOrigin, pinnedTLSDeviceSecret)
	source := startPinnedProviderProxy(t, pinnedTLSCredential(upstream.URL, fingerprint, runtimeidentity.SpaceID(pinnedTLSWSCoreID)))

	connection, response, err := dialPinnedProviderWebSocket(t, source.URL)
	if err != nil {
		t.Fatalf("pinned-TLS websocket 端到端转发失败: %v (response=%v)", err, response)
	}
	defer connection.Close()
	if err := connection.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, message, err := connection.ReadMessage()
	if err != nil || string(message) != "connected" {
		t.Fatalf("未收到 Core 升级响应: message=%q err=%v", message, err)
	}

	observed := record.snapshot()
	if observed.requests != 1 {
		t.Fatalf("Core 收到请求数 = %d，期望 1", observed.requests)
	}
	if observed.authorization != "AmitiaDevice "+pinnedTLSDeviceSecret {
		t.Fatalf("Authorization = %q", observed.authorization)
	}
	if observed.token != "" || observed.localToken != "" {
		t.Fatalf("本机 token 泄漏: token=%q localToken=%q", observed.token, observed.localToken)
	}
	if observed.path != pinnedTLSWSSessionPath || observed.ticket != "one-use" {
		t.Fatalf("路径或票据错误: path=%q ticket=%q", observed.path, observed.ticket)
	}
	if observed.origin != pinnedTLSWSOrigin {
		t.Fatalf("Origin = %q", observed.origin)
	}
	if observed.spaceID != pinnedTLSWSCoreID || observed.deviceID != "dev_pinned_tls_ws" || observed.runtimeID != "rt_pinned_tls_ws" {
		t.Fatalf("设备身份头错误: space=%q device=%q runtime=%q", observed.spaceID, observed.deviceID, observed.runtimeID)
	}
}

func TestProviderProxyPinnedTLSRejectsWrongFingerprint(t *testing.T) {
	address := pinnedTLSUsableAddress(t)
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate, _, err := lan.Certificate(privateKey, pinnedTLSWSCoreID, []net.IP{address}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	upstream, record := startPinnedTLSUpstream(t, address, certificate, pinnedTLSWSOrigin, pinnedTLSDeviceSecret)
	wrongKeyHash := sha256.Sum256([]byte("a-different-public-key"))
	source := startPinnedProviderProxy(t, pinnedTLSCredential(upstream.URL, hex.EncodeToString(wrongKeyHash[:]), runtimeidentity.SpaceID(pinnedTLSWSCoreID)))

	started := time.Now()
	connection, response, err := dialPinnedProviderWebSocket(t, source.URL)
	if err == nil {
		_ = connection.Close()
		t.Fatal("指纹不匹配时仍建立连接")
	}
	if !errors.Is(err, websocket.ErrBadHandshake) {
		t.Fatalf("错误类型 = %v，期望 websocket.ErrBadHandshake", err)
	}
	if response == nil || response.StatusCode != http.StatusBadGateway {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("响应状态 = %d，期望 502", status)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("拒绝耗时 %v，疑似挂起", elapsed)
	}
	if observed := record.snapshot(); observed.requests != 0 {
		t.Fatalf("指纹校验失败后仍有请求到达 Core: %d", observed.requests)
	}
}

func TestProviderProxyPinnedTLSRejectsCoreIdentityMismatch(t *testing.T) {
	address := pinnedTLSUsableAddress(t)
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate, fingerprint, err := lan.Certificate(privateKey, pinnedTLSWSCoreID, []net.IP{address}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	upstream, record := startPinnedTLSUpstream(t, address, certificate, pinnedTLSWSOrigin, pinnedTLSDeviceSecret)
	source := startPinnedProviderProxy(t, pinnedTLSCredential(upstream.URL, fingerprint, runtimeidentity.SpaceID("core-different-from-certificate")))

	started := time.Now()
	connection, response, err := dialPinnedProviderWebSocket(t, source.URL)
	if err == nil {
		_ = connection.Close()
		t.Fatal("核心身份不匹配时仍建立连接")
	}
	if !errors.Is(err, websocket.ErrBadHandshake) {
		t.Fatalf("错误类型 = %v，期望 websocket.ErrBadHandshake", err)
	}
	if response == nil || response.StatusCode != http.StatusBadGateway {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("响应状态 = %d，期望 502", status)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("拒绝耗时 %v，疑似挂起", elapsed)
	}
	if observed := record.snapshot(); observed.requests != 0 {
		t.Fatalf("核心身份校验失败后仍有请求到达 Core: %d", observed.requests)
	}
}

func TestProviderProxyPinnedTLSRejectsInvalidFingerprint(t *testing.T) {
	address := pinnedTLSUsableAddress(t)
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate, _, err := lan.Certificate(privateKey, pinnedTLSWSCoreID, []net.IP{address}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	upstream, record := startPinnedTLSUpstream(t, address, certificate, pinnedTLSWSOrigin, pinnedTLSDeviceSecret)
	source := startPinnedProviderProxy(t, pinnedTLSCredential(upstream.URL, "not-a-fingerprint", runtimeidentity.SpaceID(pinnedTLSWSCoreID)))

	started := time.Now()
	connection, response, err := dialPinnedProviderWebSocket(t, source.URL)
	if err == nil {
		_ = connection.Close()
		t.Fatal("非法指纹仍建立连接")
	}
	if !errors.Is(err, websocket.ErrBadHandshake) {
		t.Fatalf("错误类型 = %v，期望 websocket.ErrBadHandshake", err)
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("响应状态 = %d，期望 403", status)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("拒绝耗时 %v，疑似挂起", elapsed)
	}
	if observed := record.snapshot(); observed.requests != 0 {
		t.Fatalf("非法指纹仍到达 Core: %d", observed.requests)
	}
}
