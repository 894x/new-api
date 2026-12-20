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
import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { doubao } from '../../../lib/__tests__/doubao-templates'
import type { ParameterCapabilityConfig } from '../../../types'
import { ParameterCapabilityTemplatePanel } from '../parameter-capability-template-panel'

function renderPanel(
  config: ParameterCapabilityConfig = {},
  onApply = vi.fn()
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ParameterCapabilityTemplatePanel
        models={[]}
        config={config}
        onApply={onApply}
      />
    </QueryClientProvider>
  )
}

describe('parameter capability templates', () => {
  it('allows a retry after a failed catalog load and handles an empty catalog', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ data: { success: true, data: [] } })
    renderPanel()
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('No data available')).toBeVisible()
    expect(get).toHaveBeenCalledWith(
      '/api/channel/parameter-capability-templates'
    )
    expect(screen.queryByRole('button', { name: 'Apply template' })).toBeNull()
  })

  it('distinguishes same-name templates from different providers and applies only the selected rules', async () => {
    const user = userEvent.setup()
    const onApply = vi.fn()
    const native = {
      name: 'Native',
      channelTypes: [7],
      templates: [
        {
          name: 'Seedance 2.0',
          model: 'native',
          parameters: { temperature: { min: 0, supported: false } },
        },
      ],
    }
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: [doubao, native] },
    })
    renderPanel({}, onApply)
    const picker = await screen.findByRole('combobox', {
      name: 'Built-in templates',
    })
    await user.click(picker)
    await user.click(await screen.findByRole('option', { name: /Native/ }))
    expect(screen.getByLabelText('Upstream model name')).toHaveValue('native')
    expect(onApply).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Apply template' }))
    expect(onApply.mock.calls[0][0].rules[0].parameters).toEqual({
      temperature: { min: 0, supported: false },
    })
  })

  it('fills the remaining height with a scrollable preview above the apply button', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: [doubao] },
    })
    renderPanel()
    const preview = await screen.findByLabelText(
      'Template configuration preview'
    )
    expect(preview).toHaveClass('flex-1', 'min-h-32', 'overflow-auto')
    const controls = screen.getByRole('group', { name: 'Built-in templates' })
    expect(controls).toHaveClass('flex', 'flex-wrap', 'items-center')
    expect(controls).toContainElement(screen.getByRole('combobox'))
    expect(controls).toContainElement(
      screen.getByLabelText('Upstream model name')
    )
    expect(controls).toContainElement(screen.getByRole('checkbox'))
    expect(controls).toContainElement(
      screen.getByRole('button', { name: 'Apply template' })
    )
    expect(controls).not.toContainElement(preview)
    expect(
      screen.getByRole('link', { name: 'API Documentation' })
    ).toHaveAttribute('href', doubao.templates[0].documentation)
  })

  it('previews a selected template and copies it for an editable upstream alias', async () => {
    const onApply = vi.fn()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: [doubao] },
    })
    renderPanel({}, onApply)
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('combobox', { name: 'Built-in templates' })
    )
    await user.click(
      await screen.findByRole('option', { name: /Seedance 2.0 Fast/ })
    )
    fireEvent.change(screen.getByLabelText('Upstream model name'), {
      target: { value: 'sls-fast-alias' },
    })
    expect(
      screen.getByLabelText('Template configuration preview').textContent
    ).toContain('sls-fast-alias')
    expect(onApply).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Apply template' }))
    const config = onApply.mock.calls[0][0]
    expect(config.rules[0].selector).toEqual({
      type: 'exact',
      value: 'sls-fast-alias',
    })
    expect(config.rules[0].parameters.resolution.allowed_values).toEqual([
      '480p',
      '720p',
    ])
    expect(config.rules[0].parameters.duration.allowed_values).toContain('-1')
    expect(config.rules[0].parameters.duration.participate_in_selection).toBe(
      false
    )
  })

  it('preserves existing constraints by default and previews explicit replacement', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: [doubao] },
    })
    renderPanel({ defaults: { duration: { max: 8 } } })
    await screen.findByLabelText('Template configuration preview')
    const preview = () =>
      JSON.parse(
        screen.getByLabelText('Template configuration preview').textContent ||
          '{}'
      )
    expect(preview().rules[0].parameters.duration.max).toBe(8)
    const replace = screen.getByRole('checkbox', {
      name: 'Replace existing constraints for template parameters',
    })
    expect(replace).not.toBeChecked()
    await userEvent.click(replace)
    expect(replace).toBeChecked()
    expect(preview().rules[0].parameters.duration.max).toBe(15)
    fireEvent.change(screen.getByLabelText('Upstream model name'), {
      target: { value: '  ' },
    })
    expect(
      screen.getByRole('button', { name: 'Apply template' })
    ).toBeDisabled()
  })
})
