import { apiClient } from './client'
import type { GuideChapterId } from '@/utils/beginnerGuide'

export interface GuideChapterContent {
  title: string
  description: string
  markdown: string
  position?: number
  hidden?: boolean
  use_default?: boolean
}

export type GuideLanguage = 'zh' | 'en'
export type GuideContent = Partial<Record<GuideLanguage, Partial<Record<GuideChapterId, GuideChapterContent>>>>

export interface GuideDocument {
  revision: number
  draft: GuideContent
  published: GuideContent
  updated_at: string | null
  published_at: string | null
}

export interface PublishedGuide {
  content: GuideContent
  published_at: string | null
}

export const beginnerGuideAPI = {
  async upload(file: File) {
    return (await apiClient.post<{ id: string }>('/admin/settings/beginner-guide/images', file, {
      headers: { 'Content-Type': file.type }
    })).data
  },
  async image(id: string, preview: boolean) {
    const base = preview ? '/admin/settings/beginner-guide' : '/beginner-guide'
    return (await apiClient.get<Blob>(base + '/images/' + id, { responseType: 'blob' })).data
  },
  async published() {
    return (await apiClient.get<PublishedGuide>('/beginner-guide')).data
  },
  async admin() {
    return (await apiClient.get<GuideDocument>('/admin/settings/beginner-guide')).data
  },
  async save(revision: number, content: GuideContent, publish = false) {
    return (await apiClient.request<GuideDocument>({
      url: `/admin/settings/beginner-guide/${publish ? 'publish' : 'draft'}`,
      method: publish ? 'POST' : 'PUT',
      data: { revision, content },
    })).data
  },
}
