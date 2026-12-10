package coordination

import (
	"errors"
	"fmt"
	"strings"
)

var ErrCoordinationOwnerUnavailable = errors.New("无法解析设备唯一 Owner")

type PolicySource interface {
	Policy(space, device string) (Policy, error)
}

// ResolveUniqueOwner 返回目标设备在本机/远程统筹下的唯一 Owner：
// 已接入统筹中心的设备归中心所有，未接入的设备归设备自己所有。
func ResolveUniqueOwner(source PolicySource, space, core, target string) (string, error) {
	space = strings.TrimSpace(space)
	core = strings.TrimSpace(core)
	target = strings.TrimSpace(target)
	if space == "" || core == "" || target == "" {
		return "", fmt.Errorf("%w: space/core/target 必填", ErrCoordinationOwnerUnavailable)
	}
	policy, err := source.Policy(space, target)
	if err != nil {
		return "", fmt.Errorf("%w: device=%s: %w", ErrCoordinationOwnerUnavailable, target, err)
	}
	if policy.Coordinated {
		return core, nil
	}
	return target, nil
}
