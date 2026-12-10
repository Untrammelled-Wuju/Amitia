package event

import (
	"context"
	"fmt"
)

// ActivationTrigger 标识按需激活需求的来源，装配方映射到 enablement.TriggerKind。
type ActivationTrigger string

const (
	ActivationTriggerEvent ActivationTrigger = "event"
	ActivationTriggerTask  ActivationTrigger = "task"
	ActivationTriggerPage  ActivationTrigger = "page"
)

func (t ActivationTrigger) Valid() bool {
	switch t {
	case ActivationTriggerEvent, ActivationTriggerTask, ActivationTriggerPage:
		return true
	}
	return false
}

// DeliveryActivationFunc 在投递前确保目标扩展宿主就绪。
type DeliveryActivationFunc func(ctx context.Context, extensionID string, trigger ActivationTrigger) error

// DeliveryActivationInterceptor 在投递前按事件触发按需激活。
type DeliveryActivationInterceptor struct {
	inner    RuntimeDeliveryCallback
	activate DeliveryActivationFunc
}

func NewDeliveryActivationInterceptor(inner RuntimeDeliveryCallback, activate DeliveryActivationFunc) *DeliveryActivationInterceptor {
	return &DeliveryActivationInterceptor{inner: inner, activate: activate}
}

func (i *DeliveryActivationInterceptor) HandleDelivery(ctx context.Context, delivery Delivery, envelope EventEnvelope, sub *ResolvedSubscription) error {
	if i == nil {
		return fmt.Errorf("%w: interceptor is nil", ErrRuntimeUnavailable)
	}
	if i.activate != nil && delivery.ExtensionID != "" {
		if err := i.activate(ctx, delivery.ExtensionID, ActivationTriggerEvent); err != nil {
			return fmt.Errorf("event: activate extension %s before delivery: %w", delivery.ExtensionID, err)
		}
	}
	if i.inner == nil {
		return nil
	}
	return i.inner(ctx, delivery, envelope, sub)
}
