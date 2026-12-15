import { apiClient } from "@/composables/useApi";
import type {
  TemporalProfile,
  TemporalSnapshot,
} from "./types";

export async function getTemporalProfile() {
  return (await apiClient.get<TemporalProfile>("/api/temporal/profile")).data;
}
export async function updateTemporalProfile(profile: TemporalProfile) {
  return (
    await apiClient.put<TemporalProfile>("/api/temporal/profile", profile)
  ).data;
}
export async function getTemporalSnapshot(characterId = "", channel = "web") {
  return (
    await apiClient.get<TemporalSnapshot>("/api/temporal/snapshot", {
      params: { characterId, channel },
    })
  ).data;
}

export type * from "./types";
