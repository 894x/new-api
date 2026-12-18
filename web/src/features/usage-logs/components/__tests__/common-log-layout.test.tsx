/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'

import { DataTableView } from '@/components/data-table'
import { formatTimestampToDate } from '@/lib/format'

import { usageLogSchema } from '../../data/schema'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { UsageLogsProvider } from '../usage-logs-provider'

const channelName = 'https://maas.example.com/production'
const username = 'long-username@example.com'
const log = usageLogSchema.parse({
  id: 1,
  user_id: 7,
  created_at: 1788840000,
  type: 2,
  content: '',
  channel: 198,
  channel_name: channelName,
  username,
})

function CommonLogTable(props: { other?: string }) {
  const table = useReactTable({
    data: [{ ...log, other: props.other ?? log.other }],
    columns: useCommonLogsColumns(true, false),
    getCoreRowModel: getCoreRowModel(),
  })
  return <DataTableView table={table} applyHeaderSize />
}

function renderTable(other?: string) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <UsageLogsProvider>
        <CommonLogTable other={other} />
      </UsageLogsProvider>
    </QueryClientProvider>
  )
}

it('shows actual retries and opens the ordered capacity skips from the keyboard', async () => {
  const user = userEvent.setup()
  renderTable(
    JSON.stringify({
      admin_info: {
        use_channel: ['198', '211', '205', '59'],
        upstream_retry_count: 1,
        request_policy: [
          {
            attempt: 2,
            channel_id: 211,
            decision: {
              action: 'skip',
              reason: 'capacity_rpm',
              source: 'local',
            },
          },
          {
            attempt: 3,
            channel_id: 205,
            decision: {
              action: 'skip',
              reason: 'capacity_tpm',
              source: 'local',
            },
          },
        ],
      },
    })
  )
  const trigger = screen.getByRole('button', { name: /Retry Chain/ })
  expect(trigger).toHaveTextContent('1')
  trigger.focus()
  await user.keyboard('{Enter}')
  expect(await screen.findByRole('dialog')).toHaveTextContent(
    /198.*211.*Skipped.*RPM.*205.*Skipped.*TPM.*59/
  )
  expect(trigger).toHaveAttribute('aria-expanded', 'true')
  await user.keyboard('{Escape}')
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})

it('uses the recorded HTTP attempt ordinal for an older log without guessing the skipped limits', async () => {
  const user = userEvent.setup()
  renderTable(
    JSON.stringify({
      admin_info: {
        use_channel: ['198', '211', '205', '59'],
        upstream_transport: [
          { attempt: 1, channel_id: 198 },
          { attempt: 2, channel_id: 59 },
        ],
      },
    })
  )
  const trigger = screen.getByRole('button', { name: /Actual retries · 1/ })
  await user.click(trigger)
  const dialog = await screen.findByRole('dialog')
  expect(dialog).toHaveTextContent('198 → 211 → 205 → 59')
  expect(dialog).not.toHaveTextContent('Skipped')
})

it('keeps the full timestamp on one line without reserving a proportional share of wide tables', () => {
  renderTable()
  const timeColumn = screen.getByRole('table').querySelector('col')
  expect(Number.parseFloat(timeColumn?.style.width ?? '')).toBeLessThanOrEqual(
    1
  )
  expect(screen.getByText(formatTimestampToDate(log.created_at))).toHaveClass(
    'whitespace-nowrap'
  )
})

it('lets long channel names use the full cell before truncating', () => {
  renderTable()
  const channel = screen.getByText(channelName)
  expect(channel).toHaveClass('min-w-full', 'truncate')
  expect(channel.parentElement).toHaveClass('w-full')
  expect(channel.parentElement).not.toHaveClass(/^max-w-\[/)
})

it('lets the username fill the space beside the avatar before truncating', () => {
  renderTable()
  expect(screen.getByRole('button', { name: /long-username/ })).toHaveClass(
    'w-full'
  )
  expect(screen.getByText(username)).toHaveClass('grow', 'truncate')
  expect(screen.getByText(username)).not.toHaveClass(/^max-w-\[/)
})
