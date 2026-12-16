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
import { render, screen, within } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { LogStatCards } from '../log-stat-cards'

afterEach(() => {
  vi.restoreAllMocks()
})

test('dashboard shows cache reads and writes separately without adding them to token totals', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: [
        { created_at: 100, token_used: 12 },
        {
          created_at: 200,
          token_used: 20,
          cache_read_tokens: 10,
          cache_creation_tokens: 3,
        },
        {
          created_at: 300,
          token_used: 15,
          cache_read_tokens: 6,
          cache_creation_tokens: 4,
        },
      ],
    },
  })
  render(<LogStatCards />)
  const reads = screen.getByRole('group', { name: 'Cache Read' })
  expect(await within(reads).findByText('16')).toBeVisible()
  expect(reads).toHaveAttribute('aria-busy', 'false')
  expect(
    within(screen.getByRole('group', { name: 'Cache Write' })).getByText('7')
  ).toBeVisible()
  expect(
    within(screen.getByRole('group', { name: 'Total Tokens' })).getByText('47')
  ).toBeVisible()
  expect(screen.getAllByRole('group')).toHaveLength(7)
})
