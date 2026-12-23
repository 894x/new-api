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
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18n from 'i18next'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { MatrixCellEditor } from '../components/matrix-cell-editor'
import type { MatrixCell } from '../types'
import { createMatrixFixture, createMatrixQueryFixture } from './fixtures'

let queryFixture: ReturnType<typeof createMatrixQueryFixture>
afterEach(() => {
  queryFixture?.client.clear()
  useSystemConfigStore
    .getState()
    .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
})

function renderEditor(canWrite = true, overrides?: Partial<MatrixCell>) {
  queryFixture = createMatrixQueryFixture()
  const close = vi.fn()
  const fixture = createMatrixFixture()
  render(
    <MatrixCellEditor
      cell={{ ...fixture.cells[0], ...overrides }}
      canWrite={canWrite}
      trigger={null}
      onClose={close}
    />,
    { wrapper: queryFixture.wrapper }
  )
  return { close, fixture }
}

test.each(['zhCN', 'zhTW'])(
  'renders effective values in the %s interface language',
  async (language) => {
    await i18n.changeLanguage(language)
    try {
      renderEditor()
      expect(screen.getByText('Effective: 500')).toBeVisible()
    } finally {
      await i18n.changeLanguage('en')
    }
  }
)

test('saves explicit zero and null inheritance for only the selected channel-model pair', async () => {
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true, data: [] } })
  const { close } = renderEditor()
  expect(
    screen.getByText('Upstream model', { exact: false })
  ).toHaveTextContent('provider-a')
  expect(screen.getByLabelText('RPM')).toHaveValue('')
  expect(screen.getByLabelText('TPM')).toHaveValue('0')
  fireEvent.change(screen.getByLabelText('RPM'), { target: { value: '0' } })
  fireEvent.change(screen.getByLabelText('TPM'), { target: { value: '' } })
  fireEvent.change(screen.getByLabelText('Priority'), {
    target: { value: '12' },
  })
  fireEvent.change(screen.getByLabelText('Weight'), { target: { value: '30' } })
  fireEvent.change(screen.getByLabelText('Upstream cost discount'), {
    target: { value: '0.003125' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/channel/7/model-routing-overrides',
      {
        overrides: [
          {
            channel_id: 7,
            model: 'model-a',
            rpm_override: 0,
            tpm_override: null,
            priority_override: 12,
            weight_override: 30,
            cost_discount_override: 0.003125,
          },
        ],
      },
      expect.anything()
    )
  )
  expect(close).toHaveBeenCalledOnce()
})

test('rejects invalid fields with field-level errors and focuses the first error', async () => {
  const patch = vi.spyOn(api, 'patch')
  renderEditor()
  fireEvent.change(screen.getByLabelText('RPM'), { target: { value: '-1' } })
  fireEvent.change(screen.getByLabelText('TPM'), {
    target: { value: '9007199254740992' },
  })
  fireEvent.change(screen.getByLabelText('Weight'), {
    target: { value: '2.5' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(screen.getByLabelText('RPM')).toHaveAttribute('aria-invalid', 'true')
  )
  expect(screen.getByLabelText('TPM')).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByLabelText('Weight')).toHaveAttribute(
    'aria-invalid',
    'true'
  )
  await waitFor(() => expect(screen.getByLabelText('RPM')).toHaveFocus())
  expect(screen.getByLabelText('RPM')).toHaveAccessibleDescription(
    expect.stringContaining('Enter an integer')
  )
  expect(patch).not.toHaveBeenCalled()
})

test('reset restores inheritance and a failed save keeps drafts available for retry', async () => {
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValueOnce({ data: { success: false } })
    .mockResolvedValue({ data: { success: true, data: [] } })
  const { close } = renderEditor()
  fireEvent.click(
    screen.getByRole('button', { name: 'Reset to channel defaults' })
  )
  for (const label of [
    'RPM',
    'TPM',
    'Priority',
    'Weight',
    'Upstream cost discount',
  ]) {
    expect(screen.getByLabelText(label)).toHaveValue('')
  }
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Failed to update model routing overrides.'
  )
  expect(close).not.toHaveBeenCalled()
  expect(screen.getByLabelText('TPM')).toHaveValue('')
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(patch).toHaveBeenLastCalledWith(
    '/api/channel/7/model-routing-overrides',
    {
      overrides: [
        {
          channel_id: 7,
          model: 'model-a',
          rpm_override: null,
          tpm_override: null,
          priority_override: null,
          weight_override: null,
          cost_discount_override: null,
        },
      ],
    },
    expect.anything()
  )
})

test('read-only access exposes effective configuration without editable controls', () => {
  renderEditor(false)
  expect(screen.getByRole('combobox', { name: 'Pricing mode' })).toBeDisabled()
  const dialog = screen.getByRole('dialog')
  expect(
    within(dialog).getByText('You have read-only access to routing overrides.')
  ).toBeVisible()
  for (const label of ['RPM', 'TPM', 'Priority', 'Weight']) {
    expect(screen.getByLabelText(label)).toBeDisabled()
  }
  expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Reset to channel defaults' })
  ).not.toBeInTheDocument()
})

test.each([
  ['per_second', 'Per Second'],
  ['per_image', 'Per image'],
  ['per_request', 'Per Request'],
])(
  'switching to %s requires a CNY amount and saves the USD equivalent',
  async (unit, label) => {
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CNY',
        usdExchangeRate: 7,
      },
    })
    const patch = vi
      .spyOn(api, 'patch')
      .mockResolvedValue({ data: { success: true, data: [] } })
    renderEditor()
    fireEvent.change(screen.getByLabelText('Upstream cost discount'), {
      target: { value: '0.4' },
    })
    const user = userEvent.setup()
    await user.click(screen.getByRole('combobox', { name: 'Pricing mode' }))
    await user.click(await screen.findByRole('option', { name: label }))
    const amount = screen.getByLabelText('Unit price (CNY)')
    expect(amount).toHaveValue('')
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(amount).toHaveAttribute('aria-invalid', 'true'))
    expect(patch).not.toHaveBeenCalled()
    fireEvent.change(amount, { target: { value: '0.7' } })
    await waitFor(() =>
      expect(amount).toHaveAccessibleDescription(/Effective: [¥￥]0\.7/)
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith(
        '/api/channel/7/model-routing-overrides',
        {
          overrides: [
            expect.objectContaining({
              cost_unit_override: unit,
              cost_price_override: 0.1,
              cost_discount_override: null,
            }),
          ],
        },
        expect.anything()
      )
    )
  }
)

test('opens a saved USD price in site currency and preserves it when saving other fields', async () => {
  useSystemConfigStore.getState().setConfig({
    currency: {
      ...DEFAULT_CURRENCY_CONFIG,
      quotaDisplayType: 'CNY',
      usdExchangeRate: 7,
    },
  })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true, data: [] } })
  renderEditor(true, {
    cost_unit_override: 'per_request',
    cost_price_override: 0.12345678901234566,
  })

  const amount = screen.getByLabelText('Unit price (CNY)')
  expect(amount).toHaveValue('0.8641975230864196')
  expect(amount).toHaveAccessibleDescription(
    /Effective: [¥￥]0\.8641975230864196/
  )
  fireEvent.change(screen.getByLabelText('Weight'), { target: { value: '25' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(patch).toHaveBeenCalledWith(
      '/api/channel/7/model-routing-overrides',
      {
        overrides: [
          expect.objectContaining({
            cost_price_override: 0.12345678901234566,
            weight_override: 25,
          }),
        ],
      },
      expect.anything()
    )
  )
})

test('prices video by resolution and audio in the shared editor, then submits only the procurement rule', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        mode: 'task_expr',
        usage_schema: {
          seconds: {
            type: 'number',
            unit: 'second',
            description: { en: 'Video generation unit price' },
          },
          resolution: {
            enum: ['720p', '1080p'],
            description: { en: 'Resolution' },
          },
          generate_audio: { type: 'boolean', description: { en: 'Audio' } },
        },
      },
    },
  })
  const patch = vi
    .spyOn(api, 'patch')
    .mockResolvedValue({ data: { success: true, data: [] } })
  renderEditor()
  const user = userEvent.setup()
  await user.click(screen.getByRole('combobox', { name: 'Pricing mode' }))
  await user.click(await screen.findByRole('option', { name: 'Expression' }))
  const editor = await screen.findByRole(
    'dialog',
    { name: 'Upstream cost expression' },
    { timeout: 10000 }
  )
  const amount = await within(editor).findByLabelText(
    /Video generation unit price: Audio: No.*720p/
  )
  expect(get).toHaveBeenCalledWith(
    '/api/channel/7/cost-schema',
    expect.objectContaining({ params: { model: 'model-a' } })
  )
  fireEvent.change(amount, { target: { value: '0.1' } })
  fireEvent.change(
    within(editor).getByLabelText(
      /Video generation unit price: Audio: Yes.*1080p/
    ),
    { target: { value: '0.3' } }
  )
  fireEvent.click(within(editor).getByRole('button', { name: 'Apply' }))
  expect(patch).not.toHaveBeenCalled()
  fireEvent.click(
    await screen.findByRole('button', { name: 'Expression editor' })
  )
  expect(
    await screen.findByLabelText(/Video generation unit price: Audio: No.*720p/)
  ).toHaveDisplayValue('0.1')
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }))
  await waitFor(() => expect(patch).toHaveBeenCalledOnce())
  expect(patch).toHaveBeenCalledWith(
    '/api/channel/7/model-routing-overrides',
    {
      overrides: [
        expect.objectContaining({
          cost_unit_override: 'task_expr',
          cost_expression_override: expect.stringContaining(
            'u("generate_audio") == false'
          ),
          cost_price_override: null,
          cost_discount_override: null,
        }),
      ],
    },
    expect.anything()
  )
})
