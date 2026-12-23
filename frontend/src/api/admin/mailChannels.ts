import { apiClient } from '../client'

export interface SMTPDiagnostic {
  reason?: string
  stage?: string
  code?: number
}

export interface ChannelConfig {
  id: number
  revision: number
  enabled: boolean
  name: string
  host: string
  port: number
  username: string
  from_email: string
  from_name: string
  use_tls: boolean
  min_interval: number
}

export interface MailChannel extends ChannelConfig, SMTPDiagnostic {
  configured: boolean
  cooldown_until?: string
  last_used?: string
  sent: number
  failures: number
}

const path = '/admin/settings/mail-channels'

export const mailChannels = {
  async list() {
    return (await apiClient.get<MailChannel[]>(path)).data
  },
  async save(config: ChannelConfig, password: string) {
    return (await apiClient.put<{ id: number }>(path, { ...config, password })).data
  },
  async remove(channel: MailChannel) {
    await apiClient.delete(path + '/' + channel.id, { params: { revision: channel.revision } })
  },
  async test(id: number) {
    return (await apiClient.post<SMTPDiagnostic>(path + '/' + id + '/test', {}, { timeout: 60000 })).data
  },
}
