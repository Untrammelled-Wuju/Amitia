package asr

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

const providerTestTaskTTL = 10 * time.Minute
const maxProviderTestTasks = 128

type providerTestOwner struct {
	space  runtimeidentity.SpaceID
	device runtimeidentity.DeviceID
}

func providerTestTaskOwner(actor *auth.ActorContext) (providerTestOwner, error) {
	if actor == nil || actor.SpaceID == "" || actor.DeviceID == "" {
		return providerTestOwner{}, errors.New("ASR 测试缺少可信空间或设备身份")
	}
	return providerTestOwner{space: actor.SpaceID, device: actor.DeviceID}, nil
}

type providerTestTask struct {
	owner      providerTestOwner
	config     AsrConfig
	upstreamID string
	querying   bool
	expiry     *time.Timer
}

type providerTestTasks struct {
	mu    sync.Mutex
	tasks map[string]*providerTestTask
}

func (s *providerTestTasks) reserve(owner providerTestOwner, config AsrConfig) (string, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	key := id.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tasks) >= maxProviderTestTasks {
		return "", errors.New("ASR 测试任务数量已达上限")
	}
	if s.tasks[key] != nil {
		return "", errors.New("ASR 测试任务 ID 冲突")
	}
	if s.tasks == nil {
		s.tasks = make(map[string]*providerTestTask)
	}
	s.tasks[key] = &providerTestTask{owner: owner, config: AsrConfig{
		ApiType: config.ApiType, ApiKey: config.ApiKey, BaseURL: config.BaseURL, ResourceId: config.ResourceId,
	}}
	return key, nil
}

func (s *providerTestTasks) publish(id, upstreamID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[id]
	task.upstreamID = upstreamID
	task.expiry = time.AfterFunc(providerTestTaskTTL, func() { s.remove(id) })
}

func (s *providerTestTasks) beginQuery(id string, owner providerTestOwner) (AsrConfig, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[id]
	if task == nil || task.owner != owner || task.upstreamID == "" {
		return AsrConfig{}, "", errors.New("ASR 测试任务不存在、已结束或不属于当前设备")
	}
	if task.querying {
		return AsrConfig{}, "", errors.New("ASR 测试任务正在查询")
	}
	task.querying = true
	return task.config, task.upstreamID, nil
}

func (s *providerTestTasks) endQuery(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if task := s.tasks[id]; task != nil {
		task.querying = false
	}
}

func (s *providerTestTasks) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[id]
	if task == nil {
		return
	}
	delete(s.tasks, id)
	if task.expiry != nil {
		task.expiry.Stop()
	}
	if strings.HasPrefix(task.upstreamID, "sync:") {
		syncResults.Delete(task.upstreamID)
	}
}
