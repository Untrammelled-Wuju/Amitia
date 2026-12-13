<template>
  <div class="temporal-settings" data-amitia-ui="settings.section">
    <div class="page-header">
      <el-button type="primary" data-amitia-ui="settings.button" :loading="saving" @click="saveProfile"
        >保存设置</el-button
      >
    </div>

    <el-card shadow="never" class="settings-card" data-amitia-ui="settings.card" v-loading="loading">
      <template #header>系统时间</template>
      <div class="snapshot-readout">
        <div v-if="snapshot">
          <div class="snapshot-line">
            <span class="snapshot-label">系统本地时间</span>
            <span>{{ formatLocal(snapshot.userTime) }}</span>
          </div>
          <div class="snapshot-line">
            <span class="snapshot-label">时区</span>
            <span>{{ snapshot.userTime.timezone }}</span>
          </div>
          <div class="snapshot-line">
            <span class="snapshot-label">时段</span>
            <span>{{ snapshot.userTime.daypart }} · {{ snapshot.userTime.season }}</span>
          </div>
          <div class="snapshot-line">
            <span class="snapshot-label">UTC</span>
            <span>{{ snapshot.nowUtc }}</span>
          </div>
        </div>
        <el-alert v-else type="info" show-icon :closable="false">
          时间上下文来自 Core 所在操作系统的本地时钟，不可手动设置。
        </el-alert>
      </div>
    </el-card>

    <el-card shadow="never" class="settings-card" data-amitia-ui="settings.card" v-loading="loading">
      <el-form label-position="top" :model="profile" class="form-grid">
        <el-form-item label="时间感知">
          <el-switch
            v-model="profile.enabled"
            data-amitia-ui="component.switch"
            active-text="开启"
            inactive-text="关闭"
          />
          <div class="field-help">关闭后不会向普通聊天 Prompt 注入时间上下文。</div>
        </el-form-item>
        <el-form-item label="语言与地区">
          <el-select v-model="profile.locale" class="full-width">
            <el-option label="简体中文" value="zh-CN" />
            <el-option label="繁體中文" value="zh-TW" />
            <el-option label="English (US)" value="en-US" />
            <el-option label="日本語" value="ja-JP" />
          </el-select>
        </el-form-item>
        <el-form-item label="每周起始日">
          <el-select v-model="profile.weekStart" class="full-width">
            <el-option label="星期一" :value="1" />
            <el-option label="星期日" :value="0" />
          </el-select>
        </el-form-item>
        <el-form-item label="所在半球">
          <el-select v-model="profile.hemisphere" class="full-width">
            <el-option label="未知" value="unknown" />
            <el-option label="北半球" value="north" />
            <el-option label="南半球" value="south" />
          </el-select>
        </el-form-item>
        <el-form-item label="节日地区">
          <el-input v-model="profile.holidayRegion" class="full-width" placeholder="例如 CN / US" />
        </el-form-item>
        <el-form-item label="安静时段" class="wide-item">
          <div class="quiet-hours">
            <el-switch v-model="quietHours.enabled" active-text="启用" />
            <el-time-picker
              v-model="quietHours.start"
              value-format="HH:mm"
              format="HH:mm"
              placeholder="开始"
            />
            <span>至</span>
            <el-time-picker
              v-model="quietHours.end"
              value-format="HH:mm"
              format="HH:mm"
              placeholder="结束"
            />
          </div>
          <div class="field-help">安静时段按 Core 系统本地时间判断，仅影响通知策略。</div>
        </el-form-item>
        <el-form-item label="节日感知">
          <el-switch v-model="profile.holidayAwareness" />
        </el-form-item>
        <el-form-item label="时段感知">
          <el-switch v-model="profile.daypartAwareness" />
        </el-form-item>
        <el-form-item label="记忆时间共振">
          <el-switch v-model="profile.memoryResonance" />
        </el-form-item>
        <el-form-item label="允许共享日期提及">
          <el-switch v-model="profile.allowSharedDateMention" />
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import {
  getTemporalProfile,
  getTemporalSnapshot,
  updateTemporalProfile,
} from "@/api/temporal";
import type { CivilTimeSnapshot, TemporalProfile, TemporalSnapshot } from "@/api/temporal";

const loading = ref(false);
const saving = ref(false);
const snapshot = ref<TemporalSnapshot | null>(null);
const profile = reactive<TemporalProfile>({
  id: "",
  ownerType: "space",
  ownerId: "",
  locale: "zh-CN",
  calendarSystem: "gregorian",
  weekStart: 1,
  holidayRegion: "",
  hemisphere: "unknown",
  daypartConfigJson: "{}",
  quietHoursJson: '{"enabled":true,"start":"23:00","end":"07:00"}',
  enabled: true,
  holidayAwareness: true,
  daypartAwareness: true,
  memoryResonance: true,
  allowSharedDateMention: true,
  version: 0,
  createdAtUtc: "",
  updatedAtUtc: "",
});
const quietHours = reactive({ enabled: false, start: "23:00", end: "07:00" });

const quietHoursJSON = computed(() => JSON.stringify({ enabled: quietHours.enabled, start: quietHours.start, end: quietHours.end }));

function applyProfile(next: TemporalProfile) {
  Object.assign(profile, next);
  try {
    const parsed = JSON.parse(profile.quietHoursJson || "{}");
    quietHours.enabled = Boolean(parsed.enabled);
    quietHours.start = parsed.start || "23:00";
    quietHours.end = parsed.end || "07:00";
  } catch {
    quietHours.enabled = false;
    quietHours.start = "23:00";
    quietHours.end = "07:00";
  }
}

function formatLocal(time: CivilTimeSnapshot): string {
  return `${time.localTime} ${time.weekday}`;
}

async function load() {
  loading.value = true;
  try {
    applyProfile(await getTemporalProfile());
    snapshot.value = await getTemporalSnapshot();
  } catch (error) {
    ElMessage.error(String(error));
  } finally {
    loading.value = false;
  }
}

async function saveProfile() {
  saving.value = true;
  try {
    profile.quietHoursJson = quietHoursJSON.value;
    applyProfile(await updateTemporalProfile({ ...profile }));
  } catch (error) {
    ElMessage.error(String(error));
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<style scoped>
.page-header {
  display: flex;
  justify-content: flex-end;
  margin-bottom: 16px;
}
.settings-card {
  margin-bottom: 16px;
}
.form-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 16px;
}
.full-width {
  width: 100%;
}
.wide-item {
  grid-column: 1 / -1;
}
.field-help {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.5;
}
.snapshot-readout {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.snapshot-line {
  display: flex;
  gap: 12px;
}
.snapshot-label {
  color: var(--el-text-color-secondary);
  min-width: 96px;
}
.quiet-hours {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
</style>
