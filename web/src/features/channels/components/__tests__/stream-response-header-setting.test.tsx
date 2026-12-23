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
import { zodResolver } from '@hookform/resolvers/zod'
import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useForm } from 'react-hook-form'
import { describe, expect, it, vi } from 'vitest'

import { Form } from '@/components/ui/form'

import {
  buildSettingJSON,
  CHANNEL_FORM_DEFAULT_VALUES,
  channelFormSchema,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
  transformFormDataToUpdatePayload,
  type ChannelFormValues,
} from '../../lib/channel-form'
import { channelSchema } from '../../types'
import { ResponseOverrideSettings } from '../response-override-settings'
import { StreamResponseHeaderSetting } from '../stream-response-header-setting'

const defaults: ChannelFormValues = {
  ...CHANNEL_FORM_DEFAULT_VALUES,
  name: 'Streaming channel',
  key: 'test-key',
  models: 'test-model',
}

function SettingsForm(props: {
  onValues?: (values: ChannelFormValues) => void
  values?: ChannelFormValues
  disabled?: boolean
  onSave: (value: string) => void
}) {
  const form = useForm<ChannelFormValues>({
    resolver: zodResolver(channelFormSchema),
    defaultValues: props.values ?? defaults,
  })
  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit((values) => {
          props.onValues?.(values)
          props.onSave(buildSettingJSON(values))
        })}
      >
        <StreamResponseHeaderSetting disabled={props.disabled} />
        <ResponseOverrideSettings disabled={props.disabled} />
        <button type='submit'>Save</button>
      </form>
    </Form>
  )
}

describe('channel response overrides', () => {
  it('opts in to cache creation details and clears the setting on edit', async () => {
    const user = userEvent.setup()
    const name = 'Automatically fill cache creation details'
    const saved = vi.fn()
    const first = render(<SettingsForm onSave={vi.fn()} onValues={saved} />)
    const toggle = screen.getByRole('switch', { name })
    expect(toggle).not.toBeChecked()
    toggle.focus()
    await user.keyboard(' ')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saved).toHaveBeenCalledOnce()
    const created = transformFormDataToCreatePayload(
      saved.mock.calls[0][0]
    ).channel
    expect(JSON.parse(created.settings ?? '{}')).toMatchObject({
      fill_cache_creation_details: true,
    })
    first.unmount()
    const channel = channelSchema.parse({
      ...created,
      other: '',
      remark: '',
      id: 7,
      status: 1,
      created_time: 0,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
    })
    render(
      <SettingsForm
        values={transformChannelToFormDefaults(channel)}
        onSave={vi.fn()}
        onValues={saved}
      />
    )
    const edit = screen.getByRole('switch', { name })
    expect(edit).toBeChecked()
    await user.click(edit)
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saved).toHaveBeenCalledTimes(2)
    const updated = transformFormDataToUpdatePayload(
      saved.mock.calls[1][0],
      channel.id
    )
    expect(JSON.parse(updated.settings ?? '{}')).not.toHaveProperty(
      'fill_cache_creation_details'
    )
  })

  it('saves response header and body templates without changing stream passthrough', async ({
    onTestFinished,
  }) => {
    if (!HTMLElement.prototype.getAnimations) {
      Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
        configurable: true,
        value: () => [],
      })
      onTestFinished(() => {
        Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
      })
    }
    const user = userEvent.setup()
    const saved = vi.fn()
    render(
      <SettingsForm
        values={{ ...defaults, stream_response_headers: 'X-Existing' }}
        onSave={saved}
      />
    )
    const templates = screen.getAllByRole('button', { name: 'Fill Template' })
    await user.click(templates[0])
    await user.click(screen.getByRole('button', { name: 'Visual edit' }))
    const editor = within(
      await screen.findByRole('dialog', { name: 'Response Body Override' })
    )
    await user.click(editor.getByRole('button', { name: 'Fill Template' }))
    await user.click(editor.getByRole('button', { name: 'Save' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saved).toHaveBeenCalledOnce()
    expect(JSON.parse(saved.mock.calls[0][0])).toMatchObject({
      stream_response_headers: ['X-Existing'],
      response_header_override: { 'X-Source': 'gateway', 'X-Debug': null },
      response_body_override: {
        operations: [{ mode: 'delete', path: 'system_fingerprint' }],
      },
    })
  })

  it('restores both overrides and omits cleared settings', async () => {
    const user = userEvent.setup()
    const saved = vi.fn()
    const channel = channelSchema.parse({
      ...defaults,
      group: 'default',
      id: 1,
      created_time: 0,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
      setting: JSON.stringify({
        response_header_override: { 'X-Old': null },
        response_body_override: { model: 'alias' },
      }),
    })
    render(
      <SettingsForm
        values={transformChannelToFormDefaults(channel)}
        onSave={saved}
      />
    )
    expect(
      screen.getByRole('textbox', { name: 'Response Header Override' })
    ).toHaveValue(JSON.stringify({ 'X-Old': null }, null, 2))
    expect(
      screen.getByRole('textbox', { name: 'Response Body Override' })
    ).toHaveValue(JSON.stringify({ model: 'alias' }, null, 2))
    for (const button of screen.getAllByRole('button', { name: 'Clear' })) {
      await user.click(button)
    }
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saved).toHaveBeenCalledOnce()
    const setting = JSON.parse(saved.mock.calls[0][0])
    expect(setting).not.toHaveProperty('response_header_override')
    expect(setting).not.toHaveProperty('response_body_override')
  })

  it('locks the JSON editors, templates and visual editor together', () => {
    render(<SettingsForm disabled onSave={vi.fn()} />)
    expect(
      screen.getByRole('switch', {
        name: 'Automatically fill cache creation details',
      })
    ).toHaveAttribute('aria-disabled', 'true')
    for (const input of screen.getAllByRole('textbox', {
      name: /Response (Header|Body) Override/,
    })) {
      expect(input).toBeDisabled()
    }
    for (const button of screen.getAllByRole('button', {
      name: /Visual edit|Fill Template|Clear/,
    })) {
      expect(button).toBeDisabled()
    }
  })

  it.each([
    ['response_header_override', '{"Set-Cookie":"bad"}'],
    ['response_header_override', '{"X-Test":false}'],
    ['response_header_override', '{"X-Test":"a","x-test":"b"}'],
    ['response_header_override', JSON.stringify({ 'X-Test': 'a\r\nb' })],
    ['response_body_override', '[]'],
    [
      'response_body_override',
      '{"operations":[{"mode":"set_header","path":"X-Test"}]}',
    ],
    ['response_body_override', '{"operations":[{"mode":"delete"}]}'],
  ])('rejects invalid %s %s', (field, value) => {
    const result = channelFormSchema.safeParse({ ...defaults, [field]: value })
    expect(result.error?.issues.map((issue) => issue.path[0])).toContain(field)
  })
})

describe('channel stream response headers', () => {
  it('saves exact header names and removes blank lines and case-insensitive duplicates', async () => {
    const user = userEvent.setup()
    const saved = vi.fn()
    render(<SettingsForm onSave={saved} />)
    const input = screen.getByRole('textbox', {
      name: 'Stream response headers',
    })
    expect(input).toHaveValue('')
    fireEvent.change(input, {
      target: {
        value:
          ' Msh-Usage-Cache-Write-Tokens-5m \n\nmsh-usage-cache-write-tokens-5m\nMsh-Usage-Cache-Write-Tokens-1h',
      },
    })
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saved).toHaveBeenCalledOnce()
    expect(JSON.parse(saved.mock.calls[0][0]).stream_response_headers).toEqual([
      'Msh-Usage-Cache-Write-Tokens-5m',
      'Msh-Usage-Cache-Write-Tokens-1h',
    ])
  })

  it('restores saved headers for editing and removes the setting when cleared', async () => {
    const user = userEvent.setup()
    const saved = vi.fn()
    const channel = channelSchema.parse({
      ...defaults,
      group: 'default',
      id: 1,
      created_time: 0,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
      setting: JSON.stringify({
        stream_response_headers: ['X-First', 'X-Second'],
      }),
    })
    const values = transformChannelToFormDefaults(channel)
    render(<SettingsForm values={values} onSave={saved} />)
    const input = screen.getByRole('textbox', {
      name: 'Stream response headers',
    })
    expect(input).toHaveValue('X-First\nX-Second')
    await user.clear(input)
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saved).toHaveBeenCalledOnce()
    expect(JSON.parse(saved.mock.calls[0][0])).not.toHaveProperty(
      'stream_response_headers'
    )
    expect(JSON.parse(buildSettingJSON(defaults))).not.toHaveProperty(
      'stream_response_headers'
    )
  })

  it('disables editing when the channel settings are locked', () => {
    render(<SettingsForm disabled onSave={vi.fn()} />)
    expect(
      screen.getByRole('textbox', { name: 'Stream response headers' })
    ).toBeDisabled()
  })

  it('shows a field error and prevents saving a gateway-managed header', async () => {
    const user = userEvent.setup()
    const saved = vi.fn()
    render(<SettingsForm onSave={saved} />)
    const input = screen.getByRole('textbox', {
      name: 'Stream response headers',
    })
    await user.type(input, 'Content-Encoding')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(saved).not.toHaveBeenCalled()
  })

  it.each([
    'X Invalid',
    'X-Trace\rInjected',
    'Set-Cookie',
    'connection',
    'X'.repeat(129),
    Array.from({ length: 65 }, (_, index) => `X-Header-${index}`).join('\n'),
  ])(
    'rejects invalid, excessive or gateway-managed header names: %s',
    (value) => {
      const result = channelFormSchema.safeParse({
        ...defaults,
        stream_response_headers: value,
      })
      expect(result.success).toBe(false)
      if (!result.success) {
        expect(
          result.error.issues.some(
            (issue) => issue.path[0] === 'stream_response_headers'
          )
        ).toBe(true)
      }
    }
  )
})
