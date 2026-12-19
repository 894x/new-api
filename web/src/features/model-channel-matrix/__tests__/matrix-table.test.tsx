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
import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18n from 'i18next'
import { afterEach, assert, describe, expect, test, vi } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { MatrixTable } from '../components/matrix-table'
import { createMatrixFixture } from './fixtures'

describe('model-channel matrix table', () => {
  afterEach(() => {
    useSystemConfigStore
      .getState()
      .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
  })

  test.each([
    ['CNY', /Per image.*[¥￥]0\.021875.*Override/],
    ['TOKENS', /Per image.*\$0\.12345678901234566.*Override/],
  ] as const)(
    'shows the configured unit price with %s display',
    (quotaDisplayType, description) => {
      useSystemConfigStore.getState().setConfig({
        currency: {
          ...DEFAULT_CURRENCY_CONFIG,
          quotaDisplayType,
          usdExchangeRate: 7,
        },
      })
      const fixture = createMatrixFixture()
      fixture.cells[0].cost_unit_override = 'per_image'
      fixture.cells[0].cost_price_override =
        quotaDisplayType === 'CNY' ? 0.003125 : 0.12345678901234566
      fixture.cells[0].default_cost_discount = 0.3
      render(<MatrixTable data={fixture} busy={false} onSelect={vi.fn()} />)
      const cell = screen.getByRole('button', {
        name: 'Configure model-a on Alpha (#7)',
      })
      expect(cell).toHaveAccessibleDescription(description)
    }
  )

  test('shows explicit free cost and preserves fractional precision', () => {
    const fixture = createMatrixFixture()
    fixture.cells[0].effective_cost_discount = 0.003125
    fixture.cells[0].cost_discount_override = 0.003125
    fixture.cells[1].effective_cost_discount = 0
    fixture.cells[1].cost_discount_override = 0
    render(<MatrixTable data={fixture} busy={false} onSelect={vi.fn()} />)
    for (const [name, value] of [
      ['Configure model-a on Alpha (#7)', '0.003125'],
      ['Configure model-b on Beta (#8)', '0'],
    ]) {
      const cell = screen.getByRole('button', { name })
      const discount = within(cell).getByText(
        'Upstream cost discount'
      ).parentElement
      assert.isNotNull(discount)
      expect(within(discount).getByText(value)).toBeVisible()
      expect(within(discount).getByText('Override')).toBeInTheDocument()
      expect(within(discount).queryByText('Unknown')).not.toBeInTheDocument()
    }
  })

  test('keeps unknown discounts distinct from unlimited capacity and reveals full values and sources on hover', async () => {
    const user = userEvent.setup()
    const fixture = createMatrixFixture()
    fixture.cells[0].effective_rpm = 12345678
    const select = vi.fn()
    render(<MatrixTable data={fixture} busy={false} onSelect={select} />)
    const cell = screen.getByRole('button', {
      name: 'Configure model-a on Alpha (#7)',
    })
    expect(within(cell).getByText('Unknown')).toHaveClass(
      'text-muted-foreground'
    )
    expect(within(cell).getByText('∞')).toBeVisible()
    expect(cell).toHaveAccessibleDescription(
      /Upstream cost discount.*Unknown.*Inherit/
    )
    await user.hover(cell)
    const details = await screen.findByText('12,345,678', {
      selector: '[data-slot="tooltip-content"] *',
    })
    expect(details).toBeVisible()
    const popup = details.closest<HTMLElement>('[data-slot="tooltip-content"]')
    assert.isNotNull(popup)
    const tooltip = within(popup)
    expect(tooltip.getByText('Unlimited')).toBeVisible()
    expect(tooltip.getByText('Unknown')).toBeVisible()
    expect(tooltip.getByText('Override')).toBeVisible()
    expect(tooltip.getAllByText('Inherit')).toHaveLength(4)
    await user.click(cell)
    expect(select).toHaveBeenCalledWith(fixture.cells[0], cell)
  })

  test.each(['zhCN', 'zhTW'])(
    'renders numeric values in the %s interface language',
    async (language) => {
      await i18n.changeLanguage(language)
      try {
        const fixture = createMatrixFixture()
        fixture.cells[0].effective_rpm = 1200
        render(<MatrixTable data={fixture} busy={false} onSelect={vi.fn()} />)
        expect(screen.getByText('1,200')).toBeVisible()
      } finally {
        await i18n.changeLanguage('en')
      }
    }
  )

  test('keeps models on rows and channels on columns with inherited, unlimited and unconfigured cells', () => {
    const select = vi.fn()
    render(
      <MatrixTable
        data={createMatrixFixture()}
        busy={false}
        onSelect={select}
      />
    )
    expect(
      screen.getAllByRole('rowheader').map((header) => header.textContent)
    ).toEqual(['model-a', 'model-b'])
    expect(
      screen.getAllByRole('columnheader').map((header) => header.textContent)
    ).toEqual([
      'Model* Override',
      'Alpha#7Enableddefault',
      'Beta#8Enabledpremium',
    ])
    const cell = screen.getByRole('button', {
      name: 'Configure model-a on Alpha (#7)',
    })
    expect(within(cell).getByText('500')).toBeVisible()
    expect(within(cell).getByText('∞')).toBeVisible()
    expect(within(cell).getAllByText('Inherit')).toHaveLength(4)
    expect(within(cell).getByText('Override')).toBeInTheDocument()
    expect(cell).toHaveAccessibleDescription(
      expect.stringMatching(/RPM.*500.*Inherit.*TPM.*Unlimited.*Override/)
    )
    expect(screen.getAllByText('Not configured')).toHaveLength(2)
    fireEvent.click(cell)
    expect(select).toHaveBeenCalledWith(
      expect.objectContaining({ channel_id: 7, model: 'model-a' }),
      cell
    )
  })

  test('keeps both headers fixed and truncates long names without losing their full text', async () => {
    const fixture = createMatrixFixture()
    fixture.models = ['deepseek-very-long-public-model-name-with-no-spaces']
    fixture.channels[0].name = 'a-very-long-channel-name-with-no-spaces'
    render(<MatrixTable data={fixture} busy={false} onSelect={vi.fn()} />)
    const region = screen.getByRole('region', { name: 'Model-channel matrix' })
    expect(region).toHaveClass('overflow-auto')
    expect(region).toHaveAttribute('tabindex', '0')
    expect(screen.getByRole('rowheader')).toHaveClass('sticky', 'left-0')
    expect(screen.getByText(fixture.models[0])).toHaveClass('truncate')
    const table = screen.getByRole('table', {
      name: 'Models as rows, channels as columns.',
    })
    expect(table).toHaveClass('border-spacing-y-1')
    expect(table.querySelector('thead')).toHaveClass('sticky', 'top-0')
    expect(screen.getByRole('rowheader')).toHaveClass('table-sticky-cell')
    for (const cell of table.querySelectorAll('th, td')) {
      expect(cell).not.toHaveClass('border-b')
      expect(cell).not.toHaveClass('border-r')
    }
    expect(
      screen.getByRole('rowheader').querySelector('svg')
    ).toBeInTheDocument()
    const user = userEvent.setup()
    const modelName = screen.getByText(fixture.models[0])
    await user.hover(modelName)
    expect(
      await screen.findByText(fixture.models[0], {
        selector: '[data-slot="tooltip-content"]',
      })
    ).toBeVisible()
    expect(screen.getByRole('columnheader', { name: 'Model' })).toHaveClass(
      'sticky',
      'left-0'
    )
    expect(screen.getByText(fixture.channels[0].name)).toHaveClass('truncate')
    await user.unhover(modelName)
    region.focus()
    await user.tab()
    expect(
      await screen.findByText(fixture.channels[0].name, {
        selector: '[data-slot="tooltip-content"]',
      })
    ).toBeVisible()
  })

  test('marks disabled channels and prevents editing a stale page during loading', () => {
    const fixture = createMatrixFixture()
    fixture.channels[0].status = 2
    const select = vi.fn()
    render(<MatrixTable data={fixture} busy onSelect={select} />)
    expect(screen.getByText('Disabled')).toBeVisible()
    const cell = screen.getByRole('button', {
      name: 'Configure model-a on Alpha (#7)',
    })
    expect(cell).toBeDisabled()
    fireEvent.click(cell)
    expect(select).not.toHaveBeenCalled()
    expect(screen.getByRole('region')).toHaveAttribute('aria-busy', 'true')
  })
})
