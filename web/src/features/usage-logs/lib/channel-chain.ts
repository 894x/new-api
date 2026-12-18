import { formatNumber } from '@/lib/format'

import type { LogOtherData } from '../types'

export function getChannelChain(admin: LogOtherData['admin_info']) {
  if (
    !admin ||
    !Array.isArray(admin.use_channel) ||
    !admin.use_channel.length
  ) {
    return null
  }
  const ids = admin.use_channel

  // Policy attempts are one-based selections. The same channel may recur.
  const steps = ids.map((id, index) => ({
    selection: index + 1,
    id: String(id),
    skip: '',
  }))
  if (Array.isArray(admin.request_policy)) {
    for (const event of admin.request_policy) {
      if (event?.decision?.action !== 'skip') continue
      const step = steps[event.attempt - 1]
      if (step && step.id === String(event.channel_id)) {
        step.skip = event.decision.reason
      }
    }
  }
  let count = admin.upstream_retry_count
  // Legacy HTTP diagnostics retain the last eight transports, with their
  // original one-based attempt numbers. Selections alone cannot prove a retry.
  if (count == null && Array.isArray(admin.upstream_transport)) {
    const last = admin.upstream_transport.at(-1)
    if (last && String(last.channel_id) === steps.at(-1)?.id) {
      count = last.attempt - 1
    }
  }
  const retries =
    typeof count === 'number' &&
    Number.isSafeInteger(count) &&
    count >= 0 &&
    count < steps.length
      ? formatNumber(count)
      : null
  return {
    steps,
    retries,
    showIndicator: steps.length > 1 || Boolean(steps[0].skip),
  }
}
