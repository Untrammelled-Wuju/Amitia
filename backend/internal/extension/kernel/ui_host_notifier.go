package kernel

import (
	"context"
	"encoding/json"
	"errors"
)

var (
	ErrUIHostUnavailable            = errors.New("ui_host: notification host unavailable")
	ErrDialogHostUnavailable        = errors.New("ui_host: dialog host unavailable")
	ErrDirectoryPickHostUnavailable = errors.New("ui_host: directory pick host unavailable")
	ErrNavigationHostUnavailable    = errors.New("ui_host: navigation host unavailable")
	ErrOverlayHostUnavailable       = errors.New("ui_host: overlay host unavailable: active UI host does not support native floating overlays")
)

type NotificationHost interface {
	Notify(ctx context.Context, extensionID string, title string, body string, severity string) error
}

type DialogHost interface {
	Dialog(ctx context.Context, extensionID string, dialogID string, message string, buttons []string) (string, error)
}

type DirectoryPickHost interface {
	PickDirectory(ctx context.Context, extensionID string, requestID string, title string, startPath string) (string, error)
}

type NavigationHost interface {
	Navigate(ctx context.Context, extensionID string, target string) (NavigationReceipt, error)
}

type OverlayHost interface {
	Overlay(ctx context.Context, extensionID string, operation string, payload map[string]interface{}) (json.RawMessage, error)
}

type NavigationReceipt struct {
	RequestID     string `json:"requestId"`
	DeviceID      string `json:"deviceId"`
	HostClientID  string `json:"hostClientId"`
	HostSessionID string `json:"hostSessionId"`
	Route         string `json:"route"`
}

type UIHostNotifier interface {
	NotificationHost
	DialogHost
	DirectoryPickHost
	NavigationHost
	OverlayHost
}

type DefaultUIHostNotifier struct{}

func NewDefaultUIHostNotifier() *DefaultUIHostNotifier {
	return &DefaultUIHostNotifier{}
}

func (n *DefaultUIHostNotifier) Notify(ctx context.Context, extensionID string, title string, body string, severity string) error {
	return ErrUIHostUnavailable
}

func (n *DefaultUIHostNotifier) Dialog(ctx context.Context, extensionID string, dialogID string, message string, buttons []string) (string, error) {
	return "", ErrDialogHostUnavailable
}

func (n *DefaultUIHostNotifier) PickDirectory(ctx context.Context, extensionID string, requestID string, title string, startPath string) (string, error) {
	return "", ErrDirectoryPickHostUnavailable
}

func (n *DefaultUIHostNotifier) Navigate(ctx context.Context, extensionID string, target string) (NavigationReceipt, error) {
	return NavigationReceipt{}, ErrNavigationHostUnavailable
}

func (n *DefaultUIHostNotifier) Overlay(ctx context.Context, extensionID string, operation string, payload map[string]interface{}) (json.RawMessage, error) {
	return nil, ErrOverlayHostUnavailable
}
