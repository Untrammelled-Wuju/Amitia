// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package character

import "encoding/json"

type Character struct {
	RoleAuthority       string  `gorm:"-" json:"roleAuthority,omitempty"`
	ID                  string  `gorm:"column:id;primaryKey" json:"id"`
	SpaceID             string  `gorm:"column:space_id;not null;index" json:"-"`
	Name                string  `gorm:"column:name;not null" json:"name"`
	Avatar              string  `gorm:"column:avatar" json:"avatar"`
	Identity            string  `gorm:"column:identity" json:"identity"`
	Personality         string  `gorm:"column:personality" json:"personality"`
	SpeakingStyle       string  `gorm:"column:speaking_style" json:"speakingStyle"`
	RelationshipStyle   string  `gorm:"column:relationship_style" json:"relationshipStyle"`
	CharacterBase       string  `gorm:"column:character_base" json:"characterBase"`
	BoundaryRules       string  `gorm:"column:boundary_rules" json:"boundaryRules"`
	Description         string  `gorm:"column:description" json:"description"`
	BasePrompt          string  `gorm:"column:base_prompt" json:"basePrompt"`
	GeneratedPrompt     string  `gorm:"column:generated_prompt" json:"generatedPrompt"`
	IsDefault           int     `gorm:"column:is_default;default:0" json:"isDefault"`
	Status              string  `gorm:"column:status;default:enabled" json:"status"`
	PersonalityConfig   string  `gorm:"column:personality_config;default:{}" json:"personalityConfig"`
	ChatStyleConfig     string  `gorm:"column:chat_style_config;default:{}" json:"chatStyleConfig"`
	SceneRules          string  `gorm:"column:scene_rules;default:{}" json:"sceneRules"`
	IsActive            int     `gorm:"column:is_active;default:0" json:"isActive"`
	SortOrder           int     `gorm:"column:sort_order;default:0" json:"sortOrder"`
	CreatedAt           string  `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt           string  `gorm:"column:updated_at" json:"updatedAt"`
	LifeIdentity        string  `gorm:"column:life_identity;default:CUSTOM" json:"lifeIdentity"`
	VoiceConfigID       string  `gorm:"column:voice_config_id" json:"voiceConfigId"`
	VoiceType           string  `gorm:"column:voice_type;default:zh_female_vv_uranus_bigtts" json:"voiceType"`
	VoiceSpeed          float64 `gorm:"column:voice_speed;default:1.0" json:"voiceSpeed"`
	VoicePitch          float64 `gorm:"column:voice_pitch;default:1.0" json:"voicePitch"`
	VoiceVolume         float64 `gorm:"column:voice_volume;default:1.0" json:"voiceVolume"`
	CustomVoiceID       string  `gorm:"column:custom_voice_id" json:"customVoiceId"`
	VoiceMode           string  `gorm:"column:voice_mode;default:preset" json:"voiceMode"`
	Emotion             string  `gorm:"column:emotion" json:"emotion"`
	EmotionScale        int     `gorm:"column:emotion_scale;default:0" json:"emotionScale"`
	SilenceDuration     int     `gorm:"column:silence_duration;default:0" json:"silenceDuration"`
	ModelConfigID       int     `gorm:"column:model_config_id;not null;default:0" json:"modelConfigId"`
	ReasoningEffort     string  `gorm:"column:reasoning_effort;not null;default:''" json:"reasoningEffort"`
	ReasoningEnabled    int     `gorm:"column:reasoning_enabled;not null;default:-1" json:"reasoningEnabled"`
	Revision            int64   `gorm:"column:revision;not null;default:0" json:"revision"`
	DeletedAt           *string `gorm:"column:deleted_at" json:"-"`
}

func (Character) TableName() string { return "characters" }

type CreateCharacterRequest struct {
	VoiceConfigID     string          `json:"voiceConfigId"`
	VoiceType         string          `json:"voiceType"`
	VoiceSpeed        float64         `json:"voiceSpeed"`
	VoicePitch        float64         `json:"voicePitch"`
	VoiceVolume       float64         `json:"voiceVolume"`
	CustomVoiceID     string          `json:"customVoiceId"`
	VoiceMode         string          `json:"voiceMode"`
	Emotion           string          `json:"emotion"`
	EmotionScale      int             `json:"emotionScale"`
	SilenceDuration   int             `json:"silenceDuration"`
	IsDefault         bool            `json:"isDefault"`
	Name              string          `json:"name"`
	Identity          string          `json:"identity"`
	Personality       string          `json:"personality"`
	Avatar            string          `json:"avatar"`
	SpeakingStyle     string          `json:"speakingStyle"`
	RelationshipStyle string          `json:"relationshipStyle"`
	CharacterBase     string          `json:"characterBase"`
	BoundaryRules     string          `json:"boundaryRules"`
	Description       string          `json:"description"`
	BasePrompt        string          `json:"basePrompt"`
	LifeIdentity      string          `json:"lifeIdentity"`
	PersonalityConfig json.RawMessage `json:"personalityConfig"`
	ChatStyleConfig   string          `json:"chatStyleConfig"`
	SceneRules        string          `json:"sceneRules"`
	ModelConfigID     int             `json:"modelConfigId"`
	ReasoningEffort   string          `json:"reasoningEffort"`
	ReasoningEnabled  *int            `json:"reasoningEnabled"`
}

type UpdateCharacterRequest struct {
	IsDefault         *bool            `json:"isDefault"`
	Name              *string          `json:"name"`
	Identity          *string          `json:"identity"`
	Personality       *string          `json:"personality"`
	SpeakingStyle     *string          `json:"speakingStyle"`
	RelationshipStyle *string          `json:"relationshipStyle"`
	CharacterBase     *string          `json:"characterBase"`
	BoundaryRules     *string          `json:"boundaryRules"`
	Description       *string          `json:"description"`
	BasePrompt        *string          `json:"basePrompt"`
	Status            *string          `json:"status"`
	IsActive          *int             `json:"isActive"`
	SortOrder         *int             `json:"sortOrder"`
	LifeIdentity      *string          `json:"lifeIdentity"`
	VoiceConfigID     *string          `json:"voiceConfigId"`
	VoiceType         *string          `json:"voiceType"`
	VoiceSpeed        *float64         `json:"voiceSpeed"`
	VoicePitch        *float64         `json:"voicePitch"`
	VoiceVolume       *float64         `json:"voiceVolume"`
	CustomVoiceID     *string          `json:"customVoiceId"`
	VoiceMode         *string          `json:"voiceMode"`
	Emotion           *string          `json:"emotion"`
	EmotionScale      *int             `json:"emotionScale"`
	SilenceDuration   *int             `json:"silenceDuration"`
	PersonalityConfig *json.RawMessage `json:"personalityConfig"`
	ChatStyleConfig   *string          `json:"chatStyleConfig"`
	SceneRules        *string          `json:"sceneRules"`
	Avatar            *string          `json:"avatar"`
	ModelConfigID     *int             `json:"modelConfigId"`
	ReasoningEffort   *string          `json:"reasoningEffort"`
	ReasoningEnabled  *int             `json:"reasoningEnabled"`
}

type RoleRuntimeProfile struct {
	CharacterID       string                 `json:"characterId"`
	Name              string                 `json:"name"`
	Identity          string                 `json:"identity"`
	Personality       string                 `json:"personality"`
	SpeakingStyle     string                 `json:"speakingStyle"`
	RelationshipStyle string                 `json:"relationshipStyle"`
	CharacterBase     string                 `json:"characterBase"`
	BoundaryRules     string                 `json:"boundaryRules"`
	BasePrompt        string                 `json:"basePrompt"`
	GeneratedPrompt   string                 `json:"generatedPrompt"`
	PersonalityConfig map[string]interface{} `json:"personalityConfig"`
	ChatStyleConfig   map[string]interface{} `json:"chatStyleConfig"`
	SceneRules        map[string]interface{} `json:"sceneRules"`
	LifeIdentity      string                 `json:"lifeIdentity"`
	ModelConfigID     int                    `json:"modelConfigId"`
	ReasoningEffort   string                 `json:"reasoningEffort"`
	ReasoningEnabled  int                    `json:"reasoningEnabled"`
	Diagnostics       []string               `json:"diagnostics"`
}

func (rp *RoleRuntimeProfile) PersonalityPresetID() string {
	if rp == nil {
		return ""
	}
	if v, ok := rp.PersonalityConfig["presetId"]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
