export function formatDate(value) {
  if (!value) return '—'
  return new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

// "in 6 days", "in 3 hours", "expired".
export function relative(value) {
  if (!value) return ''
  const ms = new Date(value).getTime() - Date.now()
  if (ms <= 0) return 'expired'
  const hours = ms / 3600000
  if (hours < 1) return `in ${Math.ceil(ms / 60000)} min`
  if (hours < 48) return `in ${Math.round(hours)} hours`
  return `in ${Math.round(hours / 24)} days`
}

export const shortCommit = (sha) => (sha ? sha.slice(0, 8) : '—')
