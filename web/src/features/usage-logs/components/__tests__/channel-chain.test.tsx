import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, test } from 'vitest'

import { usageLogSchema } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { DetailsDialog } from '../dialogs/details-dialog'

function renderDetails(isAdmin: boolean, other: LogOtherData) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(['status'], {})
  const log = usageLogSchema.parse({
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 2,
    channel: 59,
    content: '',
    other: JSON.stringify(other),
  })
  render(
    <QueryClientProvider client={client}>
      <DetailsDialog
        log={log}
        isAdmin={isAdmin}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

describe('channel details', () => {
  test('marks a dual limit only on the skipped occurrence and shows zero retries', () => {
    renderDetails(true, {
      admin_info: {
        use_channel: [59, 59],
        upstream_retry_count: 0,
        request_policy: [
          {
            attempt: 1,
            channel_id: 59,
            elapsed_ms: 3,
            decision: {
              action: 'skip',
              reason: 'capacity_rpm_tpm',
              source: 'local',
            },
          },
        ],
      },
    })
    expect(
      screen.getByText('Actual retries').nextElementSibling
    ).toHaveTextContent(/^0$/)
    expect(screen.getByLabelText('Retry Chain')).toHaveTextContent(
      /59.*Skipped.*RPM.*TPM.*59$/
    )
    const skipped = screen.getByText(
      'Skipped (RPM and TPM limits)'
    ).parentElement
    expect(skipped).toHaveClass('inline-block', 'max-w-full')
    expect(skipped).toHaveTextContent(/^59/)
    expect(screen.getByLabelText('Request decision flow')).toHaveTextContent(
      /Skipped.*RPM.*TPM/
    )
  })

  test('does not infer a retry count or limit from a legacy chain', () => {
    renderDetails(true, { admin_info: { use_channel: [198, 211, 205, 59] } })
    expect(screen.getByText('Not recorded')).toBeInTheDocument()
    expect(screen.getByLabelText('Retry Chain')).toHaveTextContent(
      '198 → 211 → 205 → 59'
    )
  })

  test('hides channel diagnostics from non-admins', () => {
    renderDetails(false, {
      admin_info: { use_channel: [198, 211], upstream_retry_count: 1 },
    })
    expect(screen.queryByText('Actual retries')).toBeNull()
    expect(screen.queryByLabelText('Retry Chain')).toBeNull()
  })
})
