import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'

import { formatLogQuota } from '@/lib/format'

import { WalletStatsCard } from '../wallet-stats-card'

const user = {
  id: 1,
  username: 'wallet',
  group: 'default',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  aff_quota: 0,
  aff_history_quota: 0,
  aff_count: 0,
}

it('hides credit details until credit is enabled', () => {
  render(<WalletStatsCard user={user} />)
  expect(screen.queryByText('Credit limit')).not.toBeInTheDocument()
})

it.each([
  [500000, 0, 1500000],
  [-500000, 500000, 1000000],
  [-2000000, 2000000, 0],
])(
  'shows credit drawn and available for net balance %s',
  (quota, drawn, available) => {
    render(<WalletStatsCard user={{ ...user, quota, credit_limit: 1500000 }} />)
    expect(
      screen.getAllByRole('definition').map((item) => item.textContent)
    ).toEqual([1500000, drawn, available].map(formatLogQuota))
  }
)
