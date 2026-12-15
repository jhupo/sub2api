import type { MailPacing } from '@/api/admin/announcementMail'

export const defaultPace = (): MailPacing => ({ interval_seconds: 10, batch_size: 20, batch_pause_seconds: 120 })
export const emptyPace = (): MailPacing => ({ interval_seconds: 0, batch_size: 0, batch_pause_seconds: 0 })

export function validPace(p: MailPacing) {
  const valid = (n: number, max: number) => Number.isInteger(n) && n >= 1 && n <= max
  return valid(p.interval_seconds, 86400) && (
    (p.batch_size === 0 && p.batch_pause_seconds === 0) ||
    (valid(p.batch_size, 10000) && valid(p.batch_pause_seconds, 604800))
  )
}

export function describePace(p: MailPacing, t: (key: string, values: Record<string, number>) => string) {
  return t(p.batch_size ? 'announcementMail.batchSummary' : 'announcementMail.singleSummary', {
    seconds: p.interval_seconds, size: p.batch_size, pause: Math.max(p.interval_seconds, p.batch_pause_seconds)
  })
}
