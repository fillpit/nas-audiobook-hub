import { request } from './http'
import type {
  AICapabilities,
  AISettingsUpdate,
  AISettingsView,
  AITestResult,
  PodcastEpisode,
  PodcastEpisodeAI,
} from './types'

export const aiApi = {
  getAISettings: () => request<{ settings: AISettingsView }>('/ai/settings'),

  saveAISettings: (payload: AISettingsUpdate) =>
    request<{ settings: AISettingsView }>('/ai/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  testAISettings: (payload: { target: 'asr' | 'llm' } & AISettingsUpdate) =>
    request<AITestResult>('/ai/settings/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  getPodcastEpisodeAI: (episodeId: string) =>
    request<{ episode: PodcastEpisode; ai: PodcastEpisodeAI | null; capabilities: AICapabilities }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai`,
    ),

  transcribePodcastEpisode: (
    episodeId: string,
    payload: { autoSummarize?: boolean; autoTranslate?: boolean; force?: boolean } = {},
  ) =>
    request<{ ai: PodcastEpisodeAI | null; started: boolean }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/transcribe`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),

  translatePodcastEpisode: (episodeId: string, payload: { targetLang?: string; force?: boolean } = {}) =>
    request<{ ai: PodcastEpisodeAI | null; started: boolean }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/translate`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),

  summarizePodcastEpisode: (episodeId: string, payload: { force?: boolean } = {}) =>
    request<{ ai: PodcastEpisodeAI | null; started: boolean }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/summarize`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),

  updatePodcastEpisodeSpeakers: (episodeId: string, speakerNames: Record<string, string>) =>
    request<{ ai: PodcastEpisodeAI }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/speakers`,
      {
        method: 'PATCH',
        body: JSON.stringify({ speakerNames }),
      },
    ),

  deletePodcastEpisodeAI: (episodeId: string) =>
    request<{ ok: boolean }>(`/podcast-episodes/${encodeURIComponent(episodeId)}/ai`, {
      method: 'DELETE',
    }),
}
