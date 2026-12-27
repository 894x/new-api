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
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { ModelRequestPolicyPanel } from '../model-request-policy-panel'

const originalGetAnimations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)
beforeEach(() => {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
})
afterEach(() => {
  useAuthStore.getState().auth.setUser(null)
  if (originalGetAnimations) {
    Object.defineProperty(
      Element.prototype,
      'getAnimations',
      originalGetAnimations
    )
  } else {
    Reflect.deleteProperty(Element.prototype, 'getAnimations')
  }
})

function renderPanel() {
  const dirty = vi.fn()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelRequestPolicyPanel modelName='public/model' onDirtyChange={dirty} />
    </QueryClientProvider>
  )
  return { dirty, client }
}

describe('model request parameters', () => {
  it('keeps existing base settings usable when inspection fails and blocks retries over unsaved changes', async () => {
    const operator = userEvent.setup()
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
    const get = vi
      .spyOn(api, 'get')
      .mockResolvedValueOnce({
        data: {
          success: true,
          data: {
            model: 'public/model',
            policy_version: 1,
            param_override: { temperature: 0 },
          },
        },
      })
      .mockResolvedValueOnce({
        data: { success: false, message: 'Inspection unavailable' },
      })
    const { client } = renderPanel()
    expect(
      await screen.findByText(
        'Could not load the release. Showing base settings.'
      )
    ).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Parameter policy V2' })
    ).toBeNull()
    const open = screen.getByRole('button', { name: 'Retry' })
    expect(get).toHaveBeenLastCalledWith(
      '/api/models/parameter-policy/migration',
      { params: { model: 'public/model', user_id: 0 } }
    )
    await operator.click(screen.getByRole('button', { name: 'Clear all' }))
    expect(open).toBeDisabled()
    client.clear()
  })
  it('offers the same editable JSON and actions for all five sections and blocks invalid capability drafts', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: { model: 'public/model' } },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const { client } = renderPanel()
    const save = await screen.findByRole('button', { name: 'Save' })
    await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
    for (const label of [
      'Model capabilities',
      'Request Body Override',
      'Request Header Override',
      'Response Header Override',
      'Response Body Override',
    ]) {
      await user.click(screen.getByRole('button', { name: label }))
      const section = within(screen.getByRole('group', { name: label }))
      expect(section.getByRole('textbox', { name: label })).toBeEnabled()
      expect(section.getByRole('button', { name: 'Visual edit' })).toBeEnabled()
      expect(
        section.getByRole('button', { name: 'Fill Template' })
      ).toBeEnabled()
      expect(section.getByRole('button', { name: 'Clear' })).toBeEnabled()
    }
    await user.click(screen.getByRole('button', { name: 'Model capabilities' }))
    const invalid = '{"defaults":{"temperature":{"min":2,"max":1}}}'
    fireEvent.input(
      screen.getByRole('textbox', { name: 'Model capabilities' }),
      { target: { value: invalid } }
    )
    await user.click(
      screen.getByRole('button', { name: 'Request Body Override' })
    )
    const request = screen.getByRole('textbox', {
      name: 'Request Body Override',
    })
    fireEvent.input(request, {
      target: { value: '{"temperature":0,"store":false}' },
    })
    await user.click(save)
    const capabilities = await screen.findByRole('textbox', {
      name: 'Model capabilities',
    })
    await waitFor(() =>
      expect(capabilities).toHaveAttribute('aria-invalid', 'true')
    )
    expect(capabilities).toHaveValue(invalid)
    expect(put).not.toHaveBeenCalled()
    const section = within(
      screen.getByRole('group', { name: 'Model capabilities' })
    )
    await user.click(section.getByRole('button', { name: 'Clear' }))
    expect(capabilities).toHaveValue('')
    await user.click(section.getByRole('button', { name: 'Fill Template' }))
    await user.click(save)
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(
        '/api/models/request-policy',
        expect.objectContaining({
          parameter_capabilities: expect.objectContaining({
            defaults: expect.objectContaining({
              temperature: expect.any(Object),
            }),
          }),
          param_override: { temperature: 0, store: false },
        })
      )
    )
    client.clear()
  })

  it('preserves JSON drafts while switching views and opens the matching capability scope and header', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          model: 'public/model',
          parameter_capabilities: {
            defaults: { temperature: { max: 2 } },
            rules: [
              {
                selector: { type: 'exact', value: 'public/model' },
                parameters: { temperature: { max: 1 } },
              },
            ],
          },
          header_override: { 'X-First': 'a', 'X-Second': 'b' },
        },
      },
    })
    const { client } = renderPanel()
    const capabilities = await screen.findByRole('table', {
      name: 'Model capabilities',
    })
    await user.click(
      within(capabilities).getByRole('row', { name: /public\/model/ })
    )
    expect(screen.getByRole('spinbutton', { name: 'Maximum' })).toHaveValue(1)
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await user.click(
      screen.getByRole('button', { name: 'Request Header Override' })
    )
    await user.click(
      within(
        screen.getByRole('table', { name: 'Request Header Override' })
      ).getByRole('row', { name: /X-Second/ })
    )
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue(
      'X-Second'
    )
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
    await user.click(
      screen.getByRole('button', { name: 'Request Body Override' })
    )
    const draft = '{"store":false, "temperature":0}'
    fireEvent.input(
      screen.getByRole('textbox', { name: 'Request Body Override' }),
      { target: { value: draft } }
    )
    await user.click(
      screen.getByRole('button', { name: 'Response Header Override' })
    )
    fireEvent.input(
      screen.getByRole('textbox', { name: 'Response Header Override' }),
      { target: { value: '{"unfinished":' } }
    )
    await user.click(screen.getByRole('button', { name: 'Visual' }))
    expect(
      screen.getByRole('textbox', { name: 'Response Header Override' })
    ).toHaveValue('{"unfinished":')
    await user.click(
      screen.getByRole('button', { name: 'Request Body Override' })
    )
    expect(
      screen.getByRole('table', { name: 'Request Body Override' })
    ).toHaveTextContent('false')
    await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
    expect(
      screen.getByRole('textbox', { name: 'Request Body Override' })
    ).toHaveValue(draft)
    client.clear()
  })

  it('saves capability editor changes and preserves explicit zero overrides', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { model: 'public/model', param_override: { temperature: 0 } },
      },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const { dirty, client } = renderPanel()
    expect(await screen.findByRole('button', { name: 'Save' })).toBeDisabled()
    expect(
      screen.getByRole('button', { name: 'Model capabilities' })
    ).toBeVisible()
    await user.click(
      within(
        screen.getByRole('group', { name: 'Model capabilities' })
      ).getByRole('button', { name: 'Visual edit' })
    )
    const dialog = await screen.findByRole('dialog', {
      name: 'Model Parameter Capabilities',
    })
    expect(
      within(dialog).getByRole('button', { name: 'Model default' })
    ).toBeVisible()
    await user.click(within(dialog).getByRole('tab', { name: 'JSON Editor' }))
    fireEvent.input(
      within(dialog).getByRole('textbox', {
        name: 'Model Parameter Capabilities JSON',
      }),
      {
        target: {
          value:
            '{"defaults":{"temperature":{"max":1,"on_violation":"clamp"}}}',
        },
      }
    )
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(dirty).toHaveBeenLastCalledWith(true)
    expect(put).not.toHaveBeenCalled()
    await user.click(
      screen.getByRole('button', { name: 'Request Body Override' })
    )
    await user.click(
      within(
        screen.getByRole('group', { name: 'Request Body Override' })
      ).getByRole('button', { name: 'Visual edit' })
    )
    const overridesDialog = await screen.findByRole('dialog')
    fireEvent.input(
      within(overridesDialog).getByRole('textbox', {
        name: 'Legacy Format (JSON Object)',
      }),
      { target: { value: '{"temperature":0,"store":false}' } }
    )
    await user.click(
      within(overridesDialog).getByRole('button', { name: 'Save' })
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/api/models/request-policy', {
        model: 'public/model',
        parameter_capabilities: {
          defaults: { temperature: { max: 1, on_violation: 'clamp' } },
          rules: [],
        },
        param_override: { temperature: 0, store: false },
        header_override: {},
        response_header_override: {},
        response_body_override: {},
      })
    )
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    )
    expect(dirty).toHaveBeenLastCalledWith(false)
    client.clear()
  })

  it('keeps each selected preview separate and applies all five drafts to the form together', async () => {
    const user = userEvent.setup()
    const request = {
      operations: [
        { mode: 'set', path: 'temperature', value: 0 },
        { mode: 'delete', path: 'seed' },
      ],
    }
    const policy = {
      model: 'public/model',
      param_override: request,
      parameter_capabilities: {
        defaults: { temperature: { max: 2 }, top_p: { max: 1 } },
      },
      header_override: { 'X-First': 'a', 'X-Second': 'b' },
      response_header_override: {
        'X-Removed': null,
        'X-From': { from_body: 'id' },
      },
      response_body_override: {
        operations: [{ mode: 'set', path: 'store', value: false }],
      },
    }
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: policy },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const { client } = renderPanel()
    expect(
      await screen.findByRole('table', { name: 'Model capabilities' })
    ).toBeVisible()
    expect(screen.getAllByRole('table')).toHaveLength(1)
    await user.click(
      screen.getByRole('button', { name: 'Response Body Override' })
    )
    expect(
      screen.getByRole('table', { name: 'Response Body Override' })
    ).toHaveTextContent('false')
    await user.click(
      screen.getByRole('button', { name: 'Request Body Override' })
    )
    const table = screen.getByRole('table', { name: 'Request Body Override' })
    expect(screen.getAllByRole('table')).toHaveLength(1)
    expect(
      within(table).getByRole('row', { name: /temperature/ })
    ).toHaveTextContent('0')
    await user.click(within(table).getByRole('row', { name: /seed/ }))
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual(request.operations[1])
    await user.click(screen.getByRole('row', { name: /temperature/ }))
    const tabs = within(
      screen.getByRole('group', { name: 'Request and response overrides' })
    )
    expect(tabs.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'Model capabilities',
      'Request Body Override',
      'Request Header Override',
      'Response Header Override',
      'Response Body Override',
    ])
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual(request.operations[0])
    const seed = screen.getByRole('row', { name: /seed/ })
    await user.click(seed)
    expect(seed).toHaveAttribute('aria-selected', 'true')
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual(request.operations[1])
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Target Field Path' }),
      { target: { value: 'debug' } }
    )
    await user.click(tabs.getByRole('button', { name: 'Model capabilities' }))
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual({ temperature: { max: 2 } })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Maximum' }), {
      target: { value: '1' },
    })
    await user.click(
      screen.getByRole('button', { name: 'Request Header Override' })
    )
    const nameInput = screen.getByRole('textbox', { name: 'Name' })
    const operation = screen.getByRole('combobox', { name: 'Operation Type' })
    expect(nameInput).toHaveClass('h-8')
    expect(
      operation.closest('[data-slot="input-group"]')?.closest('.h-8')
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'X-Second' }))
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual({ 'X-Second': 'b' })
    fireEvent.change(screen.getByRole('textbox', { name: 'Value' }), {
      target: { value: 'changed' },
    })
    await user.click(
      screen.getByRole('button', { name: 'Response Header Override' })
    )
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual({ 'X-Removed': null })
    await user.click(screen.getByRole('button', { name: 'X-From' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Field Path' }), {
      target: { value: 'model' },
    })
    await user.click(
      screen.getByRole('button', { name: 'Response Body Override' })
    )
    expect(
      JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
    ).toEqual(policy.response_body_override.operations[0])
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Target Field Path' }),
      { target: { value: 'persist' } }
    )
    await user.click(
      screen.getByRole('button', { name: 'Request Body Override' })
    )
    await user.click(screen.getByRole('tab', { name: 'JSON Editor' }))
    expect(
      JSON.parse(
        (
          screen.getByRole('textbox', {
            name: 'Advanced text editing',
          }) as HTMLTextAreaElement
        ).value
      ).operations
    ).toHaveLength(2)
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' })
    )
    expect(put).not.toHaveBeenCalled()
    await user.click(await screen.findByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/api/models/request-policy', {
        model: 'public/model',
        parameter_capabilities: {
          defaults: { temperature: { max: 1 }, top_p: { max: 1 } },
          rules: [],
        },
        param_override: {
          operations: [
            request.operations[0],
            { mode: 'delete', path: 'debug' },
          ],
        },
        header_override: { 'X-First': 'a', 'X-Second': 'changed' },
        response_header_override: {
          'X-Removed': null,
          'X-From': { from_body: 'model' },
        },
        response_body_override: {
          operations: [{ mode: 'set', path: 'persist', value: false }],
        },
      })
    )
    client.clear()
  })

  it('discards staged edits on cancel and keeps duplicate headers editable until corrected', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          model: 'public/model',
          header_override: { 'X-A': 'one', 'X-B': 'two' },
        },
      },
    })
    const { client } = renderPanel()
    await user.click(
      within(
        await screen.findByRole('group', { name: 'Model capabilities' })
      ).getByRole('button', { name: 'Visual edit' })
    )
    await user.click(
      screen.getByRole('button', { name: 'Request Header Override' })
    )
    const name = screen.getByRole('textbox', { name: 'Name' })
    fireEvent.change(name, { target: { value: 'X-B' } })
    await user.click(
      screen.getByRole('button', { name: 'Response Header Override' })
    )
    expect(name).toHaveValue('X-B')
    expect(screen.getByRole('status')).toHaveTextContent(
      'Duplicate header name'
    )
    fireEvent.change(name, { target: { value: 'X-C' } })
    await user.click(
      screen.getByRole('button', { name: 'Response Header Override' })
    )
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(await screen.findByRole('button', { name: 'Save' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
    await user.click(
      screen.getByRole('button', { name: 'Request Header Override' })
    )
    expect(
      JSON.parse(
        (
          screen.getByRole('textbox', {
            name: 'Request Header Override',
          }) as HTMLTextAreaElement
        ).value
      )
    ).toEqual({ 'X-A': 'one', 'X-B': 'two' })
    client.clear()
  })
  it('keeps cleared defaults dirty after a failed save and permits retry', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { model: 'public/model', param_override: { temperature: 0.5 } },
      },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValueOnce({
        data: { success: false, message: 'Policy storage unavailable' },
      })
      .mockResolvedValueOnce({ data: { success: true } })
    const { dirty, client } = renderPanel()
    await user.click(await screen.findByRole('button', { name: 'Clear all' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Policy storage unavailable')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
    expect(dirty).toHaveBeenLastCalledWith(true)
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    )
    expect(put).toHaveBeenLastCalledWith('/api/models/request-policy', {
      model: 'public/model',
      parameter_capabilities: {},
      param_override: {},
      header_override: {},
      response_header_override: {},
      response_body_override: {},
    })
    client.clear()
  })

  it('shows a load failure without editable controls and loads defaults after retry', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get')
      .mockResolvedValueOnce({
        data: { success: false, message: 'Cannot load policy' },
      })
      .mockResolvedValueOnce({
        data: { success: true, data: { model: 'public/model' } },
      })
    const { client } = renderPanel()
    expect(await screen.findByText('Cannot load policy')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Save' })
    ).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByRole('button', { name: 'Save' })).toBeDisabled()
    client.clear()
  })
})
