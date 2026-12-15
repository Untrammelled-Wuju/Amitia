// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package character

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/requestidentity"
	"github.com/u-ai/backend/internal/sync"
	"github.com/u-ai/backend/pkg/app"
	"gorm.io/gorm"
)

type Service interface {
	List(includeDisabled bool) ([]Character, error)
	GetByID(id string) (*Character, error)
	Create(req *CreateCharacterRequest) (*Character, error)
	Update(id string, req *UpdateCharacterRequest) (*Character, error)
	Delete(id string) error
	SetActive(id string) (*Character, error)
	UpdateAvatar(id string, avatarUrl string) error
}

type AgentRoleLifecycle interface {
	EnsureRoleAgent(tx *gorm.DB, character *Character) error
	ArchiveRoleAgent(tx *gorm.DB, character *Character) error
}

type service struct {
	repo           Repository
	db             *gorm.DB
	changeRecorder sync.ChangeRecorder
	agentLifecycle AgentRoleLifecycle
}

func NewService(repo Repository, ctx *app.AppContext, recorder ...sync.ChangeRecorder) Service {
	var r sync.ChangeRecorder
	if len(recorder) > 0 {
		r = recorder[0]
	}
	return &service{repo: repo, db: ctx.DB, changeRecorder: r}
}

func (s *service) SetAgentRoleLifecycle(lifecycle AgentRoleLifecycle) {
	s.agentLifecycle = lifecycle
}

func (s *service) List(includeDisabled bool) ([]Character, error) {
	return s.repo.List(includeDisabled)
}

func (s *service) ListForSpace(includeDisabled bool, spaceID string) ([]Character, error) {
	var chars []Character
	q := s.characterOwnerQuery(s.db.Where("deleted_at IS NULL"), spaceID).Order("sort_order, created_at")
	if !includeDisabled {
		q = q.Where("status = ?", "enabled")
	}
	if err := q.Find(&chars).Error; err != nil {
		return nil, err
	}
	if chars == nil {
		chars = []Character{}
	}
	return chars, nil
}

func (s *service) GetByIDForSpace(id, spaceID string) (*Character, error) {
	c, err := s.requireCharacterOwner(id, spaceID)
	if err != nil {
		return nil, characterNotFound(err)
	}
	return c, nil
}

func (s *service) GetByID(id string) (*Character, error) {
	c, err := s.repo.FindByID(id)
	if err != nil {
		return nil, fmt.Errorf("角色不存在")
	}
	return c, nil
}

func (s *service) Create(req *CreateCharacterRequest) (*Character, error) {
	return s.CreateForSpace(req, requestidentity.CanonicalSpaceID())
}

func (s *service) CreateForSpace(req *CreateCharacterRequest, spaceID string) (*Character, error) {
	unlock := LockRoleSource(s.db)
	defer unlock()
	name, err := normalizeCharacterName(req.Name, true)
	if err != nil {
		return nil, err
	}
	reasoningEnabled := -1
	if req.ReasoningEnabled != nil {
		reasoningEnabled = *req.ReasoningEnabled
	}
	if err := s.validateCharacterModelSettings(req.ModelConfigID, req.ReasoningEffort, reasoningEnabled); err != nil {
		return nil, err
	}
	c := &Character{
		ID: uuid.New().String(), SpaceID: normalizeCharacterOwner(spaceID), Name: name, Identity: req.Identity,
		Personality: req.Personality, SpeakingStyle: req.SpeakingStyle,
		Avatar:            req.Avatar,
		RelationshipStyle: req.RelationshipStyle, CharacterBase: req.CharacterBase,
		BoundaryRules: req.BoundaryRules, Description: req.Description, BasePrompt: req.BasePrompt,
		LifeIdentity:      req.LifeIdentity,
		Status:            "enabled",
		PersonalityConfig: string(req.PersonalityConfig),
		ChatStyleConfig:   req.ChatStyleConfig,
		SceneRules:        req.SceneRules,
		ModelConfigID:     req.ModelConfigID,
		ReasoningEffort:   strings.TrimSpace(req.ReasoningEffort),
		ReasoningEnabled:  reasoningEnabled,
		VoiceConfigID:     req.VoiceConfigID,
		VoiceType:         req.VoiceType, VoiceSpeed: req.VoiceSpeed, VoicePitch: req.VoicePitch,
		VoiceVolume: req.VoiceVolume, CustomVoiceID: req.CustomVoiceID, VoiceMode: req.VoiceMode,
		Emotion: req.Emotion, EmotionScale: req.EmotionScale, SilenceDuration: req.SilenceDuration,
	}
	if c.LifeIdentity == "" {
		c.LifeIdentity = "CUSTOM"
	}
	if c.PersonalityConfig == "" || c.PersonalityConfig == "null" {
		c.PersonalityConfig = "{}"
	}
	if c.ChatStyleConfig == "" {
		c.ChatStyleConfig = "{}"
	}
	if c.SceneRules == "" {
		c.SceneRules = "{}"
	}
	if c.VoiceType == "" {
		c.VoiceType = "zh_female_vv_uranus_bigtts"
	}
	if c.VoiceSpeed == 0 {
		c.VoiceSpeed = 1.0
	}
	if c.VoicePitch == 0 && req.VoicePitch == 0 {
		c.VoicePitch = 0
	}
	if c.VoiceVolume == 0 {
		c.VoiceVolume = 1.0
	}
	if c.VoiceMode == "" {
		if c.CustomVoiceID != "" {
			c.VoiceMode = "clone"
		} else {
			c.VoiceMode = "preset"
		}
	}
	c.Revision = 1
	if req.IsDefault {
		c.IsDefault = 1
	}
	var count int64
	if err := s.characterOwnerQuery(s.db.Table("characters"), spaceID).Count(&count).Error; err == nil && count == 0 {
		c.IsDefault = 1
	}

	var createErr error
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if c.IsDefault == 1 {
			var previousDefaults []Character
			if err := s.characterOwnerQuery(tx.Where("is_default = 1 AND deleted_at IS NULL"), spaceID).Find(&previousDefaults).Error; err != nil {
				return err
			}
			for i := range previousDefaults {
				previous := &previousDefaults[i]
				newRevision := previous.Revision + 1
				result := tx.Model(&Character{}).Where("id = ? AND revision = ?", previous.ID, previous.Revision).Updates(map[string]interface{}{"is_default": 0, "revision": newRevision, "updated_at": time.Now().Format("2006-01-02 15:04:05")})
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					return fmt.Errorf("默认角色版本冲突")
				}
				previous.IsDefault, previous.Revision = 0, newRevision
				if err := s.recordCharacterChangeTx(tx, previous, sync.OpUpdate, spaceID); err != nil {
					return err
				}
			}
		}
		if err := tx.Create(c).Error; err != nil {
			return err
		}
		if err := s.ensureRoleAgent(tx, c); err != nil {
			return err
		}
		if s.changeRecorder != nil {
			payload, marshalErr := json.Marshal(map[string]interface{}{"id": c.ID, "name": c.Name, "meta": characterSyncMeta(c)})
			if marshalErr != nil {
				return marshalErr
			}
			if _, recErr := s.changeRecorder.RecordChange(tx, sync.EntityTypeCharacter, sync.EntityID(c.ID), sync.OpCreate, 1, sync.MutationID("business_character_"+c.ID+"_create_"+uuid.NewString()), normalizeCharacterChangeSpaceID(spaceID), sync.ScopeDevice, payload); recErr != nil {
				createErr = recErr
				return recErr
			}
		}
		return nil
	})
	if err != nil {
		if createErr != nil {
			return nil, fmt.Errorf("创建角色失败: %w", createErr)
		}
		return nil, fmt.Errorf("创建角色失败: %w", err)
	}

	return c, nil
}

func (s *service) Update(id string, req *UpdateCharacterRequest) (*Character, error) {
	return s.UpdateForSpace(id, req, requestidentity.CanonicalSpaceID())
}

func (s *service) UpdateForSpace(id string, req *UpdateCharacterRequest, spaceID string) (*Character, error) {
	unlock := LockRoleSource(s.db)
	defer unlock()
	_, err := s.requireCharacterOwner(id, spaceID)
	if err != nil {
		return nil, fmt.Errorf("角色不存在")
	}
	updates := make(map[string]interface{})
	if req.ModelConfigID != nil {
		if err := s.validateCharacterModelSettings(*req.ModelConfigID, "", -1); err != nil {
			return nil, err
		}
		updates["model_config_id"] = *req.ModelConfigID
	}
	if req.ReasoningEffort != nil {
		if err := s.validateCharacterModelSettings(0, *req.ReasoningEffort, -1); err != nil {
			return nil, err
		}
		updates["reasoning_effort"] = strings.TrimSpace(*req.ReasoningEffort)
	}
	if req.ReasoningEnabled != nil {
		if err := s.validateCharacterModelSettings(0, "", *req.ReasoningEnabled); err != nil {
			return nil, err
		}
		updates["reasoning_enabled"] = *req.ReasoningEnabled
	}
	if req.Name != nil {
		name, err := normalizeCharacterName(*req.Name, false)
		if err != nil {
			return nil, err
		}
		updates["name"] = name
	}
	if req.Identity != nil {
		updates["identity"] = *req.Identity
	}
	if req.Personality != nil {
		updates["personality"] = *req.Personality
	}
	if req.SpeakingStyle != nil {
		updates["speaking_style"] = *req.SpeakingStyle
	}
	if req.RelationshipStyle != nil {
		updates["relationship_style"] = *req.RelationshipStyle
	}
	if req.CharacterBase != nil {
		updates["character_base"] = *req.CharacterBase
	}
	if req.BoundaryRules != nil {
		updates["boundary_rules"] = *req.BoundaryRules
	}
	if req.Description != nil {
		updates["description"] = *req.Description
	}
	if req.BasePrompt != nil {
		updates["base_prompt"] = *req.BasePrompt
	}
	if req.Status != nil {
		updates["status"] = *req.Status
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	if req.SortOrder != nil {
		updates["sort_order"] = *req.SortOrder
	}
	if req.LifeIdentity != nil {
		updates["life_identity"] = *req.LifeIdentity
	}
	if req.VoiceConfigID != nil {
		updates["voice_config_id"] = *req.VoiceConfigID
	}
	if req.VoiceType != nil {
		updates["voice_type"] = *req.VoiceType
	}
	if req.VoiceSpeed != nil {
		updates["voice_speed"] = *req.VoiceSpeed
	}
	if req.VoicePitch != nil {
		updates["voice_pitch"] = *req.VoicePitch
	}
	if req.VoiceVolume != nil {
		updates["voice_volume"] = *req.VoiceVolume
	}
	if req.CustomVoiceID != nil {
		updates["custom_voice_id"] = *req.CustomVoiceID
	}
	if req.VoiceMode != nil {
		updates["voice_mode"] = *req.VoiceMode
	}
	if req.Emotion != nil {
		updates["emotion"] = *req.Emotion
	}
	if req.EmotionScale != nil {
		updates["emotion_scale"] = *req.EmotionScale
	}
	if req.SilenceDuration != nil {
		updates["silence_duration"] = *req.SilenceDuration
	}
	if req.PersonalityConfig != nil {
		updates["personality_config"] = string(*req.PersonalityConfig)
	}
	setExclusiveDefault := req.IsDefault != nil && *req.IsDefault
	if req.IsDefault != nil {
		if *req.IsDefault {
			updates["is_default"] = 1
		} else {
			updates["is_default"] = 0
		}
	}
	if req.ChatStyleConfig != nil {
		updates["chat_style_config"] = *req.ChatStyleConfig
	}
	if req.SceneRules != nil {
		updates["scene_rules"] = *req.SceneRules
	}
	if req.Avatar != nil {
		updates["avatar"] = *req.Avatar
	}
	if len(updates) == 0 {
		return nil, fmt.Errorf("没有可更新的字段")
	}
	var updateErr error
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var current Character
		if err := s.characterOwnerQuery(tx.Where("id = ?", id), spaceID).First(&current).Error; err != nil {
			return err
		}
		if setExclusiveDefault {
			var previousDefaults []Character
			if err := s.characterOwnerQuery(tx.Where("is_default = 1 AND id <> ? AND deleted_at IS NULL", id), spaceID).Find(&previousDefaults).Error; err != nil {
				return err
			}
			for i := range previousDefaults {
				previous := &previousDefaults[i]
				newPreviousRevision := previous.Revision + 1
				result := tx.Model(&Character{}).Where("id = ? AND revision = ?", previous.ID, previous.Revision).Updates(map[string]interface{}{"is_default": 0, "revision": newPreviousRevision, "updated_at": time.Now().Format("2006-01-02 15:04:05")})
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					return fmt.Errorf("默认角色版本冲突")
				}
				previous.IsDefault, previous.Revision = 0, newPreviousRevision
				if err := s.recordCharacterChangeTx(tx, previous, sync.OpUpdate, spaceID); err != nil {
					return err
				}
			}
		}
		newRevision := current.Revision + 1
		updates["revision"] = newRevision
		result := tx.Model(&Character{}).Where("id = ? AND revision = ? AND deleted_at IS NULL", id, current.Revision).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("角色版本冲突")
		}
		var updated Character
		if err := s.characterOwnerQuery(tx.Where("id = ?", id), spaceID).First(&updated).Error; err != nil {
			return err
		}
		if err := s.ensureRoleAgent(tx, &updated); err != nil {
			return err
		}
		if s.changeRecorder != nil {
			payload, marshalErr := json.Marshal(map[string]interface{}{"id": id, "revision": newRevision, "meta": updates})
			if marshalErr != nil {
				return marshalErr
			}
			if _, recErr := s.changeRecorder.RecordChange(tx, sync.EntityTypeCharacter, sync.EntityID(id), sync.OpUpdate, newRevision, sync.MutationID("business_character_"+id+"_update_"+uuid.NewString()), normalizeCharacterChangeSpaceID(spaceID), sync.ScopeDevice, payload); recErr != nil {
				updateErr = recErr
				return recErr
			}
		}
		return nil
	})
	if err != nil {
		if updateErr != nil {
			return nil, fmt.Errorf("更新失败: %w", updateErr)
		}
		return nil, fmt.Errorf("更新失败: %w", err)
	}
	var result Character
	if err := s.characterOwnerQuery(s.db.Where("id = ?", id), spaceID).First(&result).Error; err != nil {
		return nil, err
	}
	return &result, nil
}

func normalizeCharacterName(value string, allowDefault bool) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		if allowDefault {
			return "新角色", nil
		}
		return "", errors.New("角色名称不能为空")
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 128 || strings.ContainsAny(name, "\x00\r\n") {
		return "", errors.New("角色名称不能超过 128 个字符或包含非法字符")
	}
	return name, nil
}

func (s *service) validateCharacterModelSettings(modelConfigID int, reasoningEffort string, reasoningEnabled int) error {
	if modelConfigID < 0 {
		return errors.New("角色模型配置编号无效")
	}
	if modelConfigID > 0 {
		var count int64
		if err := s.db.Table("model_configs").Where("id = ?", modelConfigID).Count(&count).Error; err != nil {
			return fmt.Errorf("读取角色模型配置: %w", err)
		}
		if count != 1 {
			return errors.New("角色模型配置不存在")
		}
	}
	switch strings.TrimSpace(reasoningEffort) {
	case "", "low", "medium", "high", "xhigh":
	default:
		return errors.New("角色思考强度无效")
	}
	if reasoningEnabled < -1 || reasoningEnabled > 1 {
		return errors.New("角色思考模式无效")
	}
	return nil
}

func (s *service) Delete(id string) error {
	return s.DeleteForSpace(id, requestidentity.CanonicalSpaceID())
}

type RoleDataPurger interface {
	PurgeRoleData(ctx context.Context, roleID string) error
}

func (s *service) DeleteForSpace(id string, spaceID string) error {
	unlock := LockRoleSource(s.db)
	defer unlock()
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		var current Character
		if err := s.characterOwnerQuery(tx.Where("id = ?", id), spaceID).First(&current).Error; err != nil {
			return err
		}
		if current.DeletedAt != nil && *current.DeletedAt != "" {
			return enqueueRolePurgeTx(tx, id)
		}
		result := tx.Model(&Character{}).Where("id = ? AND revision = ? AND deleted_at IS NULL", id, current.Revision).Updates(map[string]interface{}{
			"deleted_at": time.Now().Format("2006-01-02 15:04:05"),
			"updated_at": time.Now().Format("2006-01-02 15:04:05"),
			"revision":   current.Revision + 1,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("角色版本冲突")
		}
		current.DeletedAt = new(string)
		if err := s.archiveRoleAgent(tx, &current); err != nil {
			return err
		}
		if current.IsDefault == 1 {
			var replacement Character
			replacementErr := s.characterOwnerQuery(tx.Where("id <> ? AND deleted_at IS NULL", id), spaceID).Order("sort_order ASC, created_at ASC, id ASC").First(&replacement).Error
			if replacementErr != nil && !errors.Is(replacementErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("选择默认角色失败: %w", replacementErr)
			}
			if errors.Is(replacementErr, gorm.ErrRecordNotFound) {
				replacement.ID = ""
			}
			if replacement.ID != "" {
				replacementRevision := replacement.Revision + 1
				update := tx.Model(&Character{}).Where("id = ? AND revision = ? AND deleted_at IS NULL", replacement.ID, replacement.Revision).Updates(map[string]interface{}{
					"is_default": 1,
					"revision":   replacementRevision,
					"updated_at": time.Now().Format("2006-01-02 15:04:05"),
				})
				if update.Error != nil {
					return update.Error
				}
				if update.RowsAffected == 0 {
					return fmt.Errorf("默认角色版本冲突")
				}
				replacement.IsDefault = 1
				replacement.Revision = replacementRevision
				if err := s.recordCharacterChangeTx(tx, &replacement, sync.OpUpdate, spaceID); err != nil {
					return err
				}
			}
		}
		if err := enqueueRolePurgeTx(tx, id); err != nil {
			return err
		}
		if s.changeRecorder != nil {
			payload, marshalErr := json.Marshal(map[string]string{"id": id})
			if marshalErr != nil {
				return marshalErr
			}
			if _, recErr := s.changeRecorder.RecordChange(tx, sync.EntityTypeCharacter, sync.EntityID(id), sync.OpDelete, current.Revision+1, sync.MutationID("business_character_"+id+"_delete_"+uuid.NewString()), normalizeCharacterChangeSpaceID(spaceID), sync.ScopeDevice, payload); recErr != nil {
				return recErr
			}
		}
		return nil
	}); err != nil {
		return err
	}
	NotifyRolePurgeQueue()
	return nil
}

func (s *service) updateCharacterFieldsForSpace(id string, updates map[string]interface{}, spaceID string) (*Character, error) {
	unlock := LockRoleSource(s.db)
	defer unlock()
	var updated Character
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var current Character
		if err := s.characterOwnerQuery(tx.Where("id = ? AND deleted_at IS NULL", id), spaceID).First(&current).Error; err != nil {
			return err
		}
		newRevision := current.Revision + 1
		copyUpdates := make(map[string]interface{}, len(updates)+2)
		for k, v := range updates {
			copyUpdates[k] = v
		}
		copyUpdates["revision"] = newRevision
		copyUpdates["updated_at"] = time.Now().Format("2006-01-02 15:04:05")
		result := tx.Model(&Character{}).Where("id = ? AND revision = ?", id, current.Revision).Updates(copyUpdates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("角色版本冲突")
		}
		if err := s.characterOwnerQuery(tx.Where("id = ?", id), spaceID).First(&updated).Error; err != nil {
			return err
		}
		if err := s.ensureRoleAgent(tx, &updated); err != nil {
			return err
		}
		return s.recordCharacterChangeTx(tx, &updated, sync.OpUpdate, spaceID)
	})
	return &updated, err
}

func (s *service) ensureRoleAgent(tx *gorm.DB, character *Character) error {
	if s.agentLifecycle == nil || character == nil {
		return nil
	}
	return s.agentLifecycle.EnsureRoleAgent(tx, character)
}

func (s *service) archiveRoleAgent(tx *gorm.DB, character *Character) error {
	if s.agentLifecycle == nil || character == nil {
		return nil
	}
	return s.agentLifecycle.ArchiveRoleAgent(tx, character)
}

func (s *service) recordCharacterChangeTx(tx *gorm.DB, c *Character, op sync.OperationType, spaceID string) error {
	if s.changeRecorder == nil || c == nil {
		return nil
	}
	payload, err := json.Marshal(map[string]interface{}{"id": c.ID, "name": c.Name, "revision": c.Revision, "meta": characterSyncMeta(c)})
	if err != nil {
		return err
	}
	_, err = s.changeRecorder.RecordChange(tx, sync.EntityTypeCharacter, sync.EntityID(c.ID), op, c.Revision, sync.MutationID("business_character_"+c.ID+"_"+string(op)+"_"+uuid.NewString()), normalizeCharacterChangeSpaceID(spaceID), sync.ScopeDevice, payload)
	return err
}

func normalizeCharacterChangeSpaceID(spaceID string) string {
	return requestidentity.NormalizeSpaceID(spaceID)
}

func characterSyncMeta(c *Character) map[string]interface{} {
	if c == nil {
		return nil
	}
	return map[string]interface{}{
		"space_id": c.SpaceID, "name": c.Name, "identity": c.Identity, "personality": c.Personality,
		"speaking_style": c.SpeakingStyle, "relationship_style": c.RelationshipStyle,
		"character_base": c.CharacterBase, "boundary_rules": c.BoundaryRules,
		"description": c.Description, "status": c.Status, "is_active": c.IsActive,
		"sort_order": c.SortOrder,
		"life_identity": c.LifeIdentity, "voice_config_id": c.VoiceConfigID,
		"voice_type": c.VoiceType, "voice_speed": c.VoiceSpeed, "voice_pitch": c.VoicePitch,
		"voice_volume": c.VoiceVolume, "custom_voice_id": c.CustomVoiceID, "voice_mode": c.VoiceMode,
		"emotion": c.Emotion, "emotion_scale": c.EmotionScale, "silence_duration": c.SilenceDuration,
		"personality_config": c.PersonalityConfig, "is_default": c.IsDefault,
		"chat_style_config": c.ChatStyleConfig, "scene_rules": c.SceneRules,
		"avatar":       c.Avatar,
		"base_prompt": c.BasePrompt, "generated_prompt": c.GeneratedPrompt,
	}
}

func (s *service) SetActive(id string) (*Character, error) {
	return s.SetActiveForSpace(id, requestidentity.CanonicalSpaceID())
}

func (s *service) SetActiveForSpace(id string, spaceID string) (*Character, error) {
	unlock := LockRoleSource(s.db)
	defer unlock()
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var chars []Character
		if err := s.characterOwnerQuery(tx.Where("deleted_at IS NULL AND (is_active = 1 OR id = ?)", id), spaceID).Find(&chars).Error; err != nil {
			return err
		}
		found := false
		for i := range chars {
			c := &chars[i]
			if c.ID == id {
				found = true
			}
			desired := 0
			if c.ID == id {
				desired = 1
			}
			if c.IsActive == desired {
				continue
			}
			newRevision := c.Revision + 1
			result := tx.Model(&Character{}).Where("id = ? AND revision = ? AND deleted_at IS NULL", c.ID, c.Revision).Updates(map[string]interface{}{"is_active": desired, "revision": newRevision, "updated_at": time.Now().Format("2006-01-02 15:04:05")})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return fmt.Errorf("角色版本冲突")
			}
			c.IsActive, c.Revision = desired, newRevision
			if err := s.recordCharacterChangeTx(tx, c, sync.OpUpdate, spaceID); err != nil {
				return err
			}
		}
		if !found {
			return fmt.Errorf("角色不存在")
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("设置活跃失败: %w", err)
	}
	return s.GetByIDForSpace(id, spaceID)
}

func (s *service) UpdateAvatar(id string, avatarUrl string) error {
	return s.UpdateAvatarForSpace(id, avatarUrl, requestidentity.CanonicalSpaceID())
}

func (s *service) UpdateAvatarForSpace(id string, avatarURL string, spaceID string) error {
	_, err := s.updateCharacterFieldsForSpace(id, map[string]interface{}{"avatar": avatarURL}, spaceID)
	return err
}
