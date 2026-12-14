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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { enUS } from 'react-day-picker/locale'
import { expect, it } from 'vitest'

import { Calendar } from '../calendar'

it('navigates to the searched year and January without selecting a day', async () => {
  const user = userEvent.setup()
  render(
    <Calendar
      mode='single'
      locale={enUS}
      captionLayout='dropdown'
      defaultMonth={new Date(2026, 6)}
      startMonth={new Date(2024, 0)}
      endMonth={new Date(2026, 11)}
    />
  )
  await user.click(screen.getByRole('combobox', { name: 'Choose the Year' }))
  await user.keyboard('2025{Enter}')
  expect(screen.getByRole('grid', { name: 'July 2025' })).toBeVisible()
  await user.click(screen.getByRole('combobox', { name: 'Choose the Month' }))
  await user.keyboard('Jan{Enter}')
  expect(screen.getByRole('grid', { name: 'January 2025' })).toBeVisible()
  expect(
    screen.queryByRole('gridcell', { selected: true })
  ).not.toBeInTheDocument()
})
