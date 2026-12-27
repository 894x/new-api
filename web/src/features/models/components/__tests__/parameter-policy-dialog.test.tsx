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

import { UserCapabilityPreviewDialog } from '@/features/users/components/user-capability-preview'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import type { PolicyMigration } from '../../parameter-policy-api'
import { RequestPolicyEditor } from '../model-request-policy-panel'
import ParameterPolicyDialog from '../parameter-policy-dialog'

const original = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)
beforeEach(() => {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
})
afterEach(() => {
  if (original) {
    Object.defineProperty(Element.prototype, 'getAnimations', original)
  } else Reflect.deleteProperty(Element.prototype, 'getAnimations')
  useAuthStore.getState().auth.setUser(null)
  vi.restoreAllMocks()
})

function migration(): PolicyMigration {
  const model = {
    model: 'public',
    parameter_capabilities: { defaults: { temperature: { min: 0, max: 2 } } },
  }
  const channels = {
    '7': {
      policy_version: 2,
      channel_type: 1,
      upstream_model: 'upstream',
      parameter_capabilities: {
        defaults: { temperature: { max: 1, participate_in_selection: true } },
      },
      param_override: {
        operations: [{ mode: 'clamp', path: 'temperature', min: 0, max: 1 }],
      },
    },
  }
  const users = {
    '42': [
      {
        model: 'public',
        routing_group: 'vip',
        policy_version: 2,
        revision: 'tuple-v1',
        parameter_capabilities: { defaults: { temperature: { max: 1.5 } } },
      },
    ],
  }
  return {
    risk: 'yellow',
    findings: [
      {
        risk: 'yellow',
        scope: 'user:42/vip/public',
        reason: 'Channel rewrites now run after user rewrites.',
        path: 'temperature',
        before: 0.8,
        after: 0.5,
      },
    ],
    sources: {
      source_digest: 'source-1',
      active_revision: '',
      user_id: 42,
      model,
      users,
      channels,
      pass_through: {},
      groups: { '7': ['vip'] },
    },
    draft: {
      media_mode: 'support_only',
      source_digest: 'source-1',
      user_id: 42,
      model: { ...model, policy_version: 2 },
      users,
      channels,
    },
  }
}

function renderPolicy(report: PolicyMigration) {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false },
    },
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: report } })
  const post = vi.spyOn(api, 'post')
  const onClose = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <ParameterPolicyDialog
        model='public'
        review={{
          report,
          draft: report.draft,
          tab: 'migration',
          onPublished: vi.fn(),
        }}
        userId={42}
        group='vip'
        onClose={onClose}
      />
    </QueryClientProvider>
  )
  return { get, post, onClose, operator: userEvent.setup() }
}

describe('parameter policy releases', () => {
  it('keeps an old migration response read-only while leaving rollback available', async () => {
    const report = migration()
    delete report.draft.media_mode
    report.sources.active_revision = 'rev-old'
    report.active = { ...report.draft, revision: 'rev-old' }
    renderPolicy(report)
    expect(
      await screen.findByRole('tab', { name: 'Related rules' })
    ).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.getByRole('tab', { name: 'Request simulation' })
    ).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('button', { name: 'Publish V2' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Roll back' })).toBeEnabled()
    expect(
      screen.getByText('This policy version cannot be migrated.')
    ).toBeVisible()
  })

  it('reviews and publishes the migrated draft instead of reusing an active V2 revision with legacy media rules', async () => {
    const report = migration()
    report.risk = 'green'
    report.sources.active_revision = 'legacy'
    report.active = {
      ...report.draft,
      revision: 'legacy',
      media_mode: undefined,
      model: {
        ...report.draft.model,
        parameter_capabilities: {
          defaults: { video_url: { media: { kind: 'video' } } },
        },
      },
    }
    report.draft.model = {
      ...report.draft.model,
      parameter_capabilities: {
        defaults: {
          '$request.video_input': { supported: false },
          temperature: { max: 0.7 },
        },
      },
    }
    report.draft.channels = {
      '7': {
        ...report.draft.channels['7'],
        param_override: {
          operations: [
            {
              mode: 'convert_media',
              kind: 'video',
              target: 'auto',
              path: 'messages.*.content.*.video_url',
              conditions: { upstream_model: 'upstream' },
              delivery: {
                kind: 'video',
                formats: { base64: { supported: true, max_media_bytes: 512 } },
                conversions: { url_to_base64: true, base64_to_url: false },
              },
            },
          ],
        },
      },
    }
    const { operator, post } = renderPolicy(report)
    post.mockResolvedValue({
      data: { success: true, data: { revision: 'next' } },
    })
    const activePreview = (
      await screen.findByRole('heading', { name: 'Current version' })
    ).nextElementSibling
    expect(activePreview).toHaveTextContent('video_url')
    expect(activePreview).not.toHaveTextContent('$request.video_input')
    const draftPreview = screen.getByRole('heading', {
      name: 'V2 draft',
    }).nextElementSibling
    expect(draftPreview).toHaveTextContent('$request.video_input')
    expect(draftPreview).toHaveTextContent('max_media_bytes')
    await operator.click(
      await screen.findByRole('tab', { name: 'Related rules' })
    )
    expect(screen.getByTitle('$request.video_input')).toBeVisible()
    expect(screen.queryByText(/video_url/)).toBeNull()
    await operator.click(screen.getByRole('button', { name: 'Publish V2' }))
    const confirm = within(
      await screen.findByRole('alertdialog', { name: 'Publish V2' })
    )
    const checks = confirm.getAllByRole('checkbox')
    expect(checks).toHaveLength(3)
    for (const checkbox of checks) await operator.click(checkbox)
    await operator.click(confirm.getByRole('button', { name: 'Continue' }))
    expect(post).toHaveBeenCalledExactlyOnceWith(
      '/api/models/parameter-policy/publish',
      {
        draft: report.draft,
        expected_revision: 'legacy',
        reviewed: true,
        backup_verified: true,
        nodes_ready: true,
      }
    )
  })

  it('blocks writes to signed plugin requests and hides private override contents in the report', async () => {
    const report = migration()
    report.sources.fixed_body = { '7': true }
    report.draft.channels['7'].param_override = {
      operations: [
        { mode: 'append', path: 'messages', value: 'private prompt' },
        { mode: 'set_header', path: 'X-Test', value: 'private header' },
      ],
    }
    const { operator, post } = renderPolicy(report)
    expect(
      await screen.findByText(/This plugin requires a fixed request body/)
    ).toBeVisible()
    expect(screen.queryByText(/private prompt|private header/)).toBeNull()
    expect(screen.getByRole('button', { name: 'Publish V2' })).toBeDisabled()
    await operator.click(screen.getByRole('tab', { name: 'Related rules' }))
    await operator.click(screen.getByRole('combobox', { name: 'Scope' }))
    await operator.click(
      await screen.findByRole('option', { name: /Channel #7/ })
    )
    expect(
      screen.queryByRole('checkbox', { name: /Pass through the normalized/ })
    ).toBeNull()
    expect(screen.queryByText(/private prompt|private header/)).toBeNull()
    expect(post).not.toHaveBeenCalled()
  })

  it('allows public rewrites on normalized pass-through while keeping the legacy channel flags unchanged', async () => {
    const report = migration()
    report.sources.pass_through = { '7': true }
    report.draft.model.param_override = { temperature: 0 }
    report.draft.channels['7'].param_override = {
      operations: [{ mode: 'pass_headers', value: ['User-Agent'] }],
    }
    const { operator } = renderPolicy(report)
    const publish = await screen.findByRole('button', { name: 'Publish V2' })
    expect(publish).toBeDisabled()
    await operator.click(screen.getByRole('tab', { name: 'Related rules' }))
    await operator.click(screen.getByRole('combobox', { name: 'Scope' }))
    await operator.click(
      await screen.findByRole('option', { name: /Channel #7/ })
    )
    await operator.click(
      screen.getByRole('checkbox', { name: /Pass through the normalized/ })
    )
    expect(publish).toBeEnabled()
    expect(report.sources.pass_through['7']).toBe(true)
    expect(report.draft.channels['7'].normalized_pass_through).toBeUndefined()
  })

  it('previews the active V2 public limits separately from the chosen channel', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    })
    vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: true,
        data: {
          policy_version: 2,
          model: {
            temperature: { min: 0.1, max: 2 },
            '$request.image_input': { supported: false },
          },
          user: {
            temperature: { max: 1.5 },
            '$request.image_input': { supported: true },
          },
          public_parameter_capabilities: {
            temperature: { max: 1.5 },
            '$request.image_input': { supported: true },
          },
          channels: [
            {
              channel_id: 7,
              channel_name: 'Vendor',
              channel: {
                temperature: { max: 0.5 },
                '$request.image_input': { supported: false },
              },
            },
          ],
        },
      },
    })
    render(
      <QueryClientProvider client={client}>
        <UserCapabilityPreviewDialog
          userId={42}
          group='vip'
          model='public'
          capabilities={{}}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    )
    const table = within(await screen.findByRole('table'))
    expect(
      table.getByRole('columnheader', { name: 'Public admission' })
    ).toBeVisible()
    expect(
      table.getByRole('columnheader', { name: 'Channel constraints' })
    ).toBeVisible()
    expect(
      table.getByRole('row', {
        name: /temperature Maximum 2 0\.5 1\.5 1\.5 User/,
      })
    ).toBeVisible()
    expect(
      table.getByRole('row', {
        name: /temperature Minimum 0\.1 .*Not set User/,
      })
    ).toBeVisible()
    expect(
      table.getByRole('row', {
        name: /Image input Support status Unsupported Unsupported Supported Supported User/,
      })
    ).toBeVisible()
    expect(screen.queryByRole('tab', { name: 'Request validation' })).toBeNull()
  })
  it('does not request privileged migration data for an ordinary administrator', () => {
    useAuthStore
      .getState()
      .auth.setUser({ id: 5, username: 'admin', role: ROLE.ADMIN })
    const { get } = renderPolicy(migration())
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(get).not.toHaveBeenCalled()
  })

  it('keeps blocked drafts offline and rolls back only the inspected revision after confirmation', async () => {
    const report = migration()
    report.risk = 'red'
    report.sources.active_revision = 'rev-a'
    report.active = { ...report.draft, revision: 'rev-a' }
    const { operator, get, post, onClose } = renderPolicy(report)
    post.mockResolvedValue({ data: { success: true, data: { revision: '' } } })
    expect(await screen.findByText('Publication blocked')).toBeVisible()
    expect(get).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Publish V2' })).toBeDisabled()
    await operator.click(screen.getByRole('button', { name: 'Roll back' }))
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Roll back',
    })
    expect(post).not.toHaveBeenCalled()
    await operator.click(
      within(confirm).getByRole('button', { name: 'Continue' })
    )
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(post).toHaveBeenCalledWith('/api/models/parameter-policy/rollback', {
      model: 'public',
      user_id: 42,
      expected_revision: 'rev-a',
    })
  })

  it('simulates the edited draft without publishing and compares the two candidate sets', async () => {
    const report = migration()
    const { operator, post } = renderPolicy(report)
    post.mockResolvedValue({
      data: {
        success: true,
        data: {
          groups: [
            {
              group: 'vip',
              admitted: true,
              normalized: { temperature: 1 },
              channels: [
                {
                  channel_id: 7,
                  eligible: true,
                  legacy_eligible: false,
                  final: { temperature: 1 },
                  verified: false,
                },
              ],
            },
          ],
        },
      },
    })
    await operator.click(
      await screen.findByRole('tab', { name: 'Related rules' })
    )
    await operator.click(
      screen.getByRole('button', { name: 'Configure capabilities' })
    )
    const editor = within(
      await screen.findByRole('dialog', {
        name: 'Model Parameter Capabilities',
      })
    )
    expect(editor.queryByText('Input conversion')).toBeNull()
    expect(editor.queryByText('On violation')).toBeNull()
    expect(editor.queryByText('Channel selection')).toBeNull()
    await operator.click(editor.getByRole('tab', { name: 'JSON Editor' }))
    fireEvent.input(
      editor.getByRole('textbox', {
        name: 'Model Parameter Capabilities JSON',
      }),
      { target: { value: '{"defaults":{"temperature":{"max":0}}}' } }
    )
    await operator.click(editor.getByRole('button', { name: 'Save' }))
    await operator.click(
      await screen.findByRole('tab', { name: 'Request simulation' })
    )
    expect(screen.getByRole('spinbutton', { name: 'User ID' })).toHaveAttribute(
      'readonly'
    )
    await operator.click(screen.getByRole('button', { name: 'Run simulation' }))
    const table = await screen.findByRole('table', { name: 'Channel checks' })
    expect(within(table).getByText('Excluded')).toBeVisible()
    expect(within(table).getByText('Eligible')).toBeVisible()
    expect(within(table).getByText('Unverified')).toBeVisible()
    expect(post).toHaveBeenCalledExactlyOnceWith(
      '/api/models/parameter-policy/simulate',
      {
        draft: {
          ...report.draft,
          model: {
            ...report.draft.model,
            parameter_capabilities: {
              defaults: { temperature: { max: 0 } },
              rules: [],
            },
          },
        },
        user_id: 42,
        group: 'vip',
        request_path: '/v1/chat/completions',
        body: {
          model: 'public',
          temperature: 0.7,
          messages: [{ role: 'user', content: 'Hello' }],
        },
      }
    )
    expect(
      report.draft.model.parameter_capabilities?.defaults?.temperature.max
    ).toBe(2)
    fireEvent.input(
      screen.getByRole('textbox', { name: 'Example request body' }),
      { target: { value: '[]' } }
    )
    await operator.click(screen.getByRole('button', { name: 'Run simulation' }))
    expect(await screen.findByText('Enter a JSON object.')).toBeVisible()
    expect(screen.queryByRole('table', { name: 'Channel checks' })).toBeNull()
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('shows removed model bounds and keeps the tuple revision with scoped channel changes', async () => {
    const report = migration()
    const { operator, post } = renderPolicy(report)
    post.mockResolvedValue({ data: { success: true, data: { groups: [] } } })
    await operator.click(
      await screen.findByRole('tab', { name: 'Related rules' })
    )
    const selectScope = screen.getByRole('combobox', { name: 'Scope' })
    await operator.click(selectScope)
    await operator.click(
      await screen.findByRole('option', { name: /User #42/ })
    )
    expect(
      within(screen.getByRole('table', { name: 'Public admission' })).getByText(
        'min'
      )
    ).toBeVisible()
    await operator.click(selectScope)
    await operator.click(
      await screen.findByRole('option', { name: /Channel #7/ })
    )
    expect(
      screen.getByText(/Channel selection still runs before this rewrite/)
    ).toBeVisible()
    await operator.click(
      screen.getByRole('button', { name: 'Configure capabilities' })
    )
    const editor = within(
      await screen.findByRole('dialog', {
        name: 'Model Parameter Capabilities',
      })
    )
    expect(editor.getByText('Channel selection')).toBeVisible()
    expect(editor.queryByText('On violation')).toBeNull()
    fireEvent.change(editor.getByRole('textbox', { name: 'Selection path' }), {
      target: { value: 'source.temperature' },
    })
    await operator.click(editor.getByRole('button', { name: 'Save' }))
    await operator.click(
      await screen.findByRole('button', {
        name: 'Configure parameter overrides',
      })
    )
    const overrides = within(
      await screen.findByRole('dialog', { name: 'Parameter Override' })
    )
    fireEvent.change(overrides.getByRole('spinbutton', { name: 'Maximum' }), {
      target: { value: '0.9' },
    })
    await operator.click(overrides.getByRole('button', { name: 'Save' }))
    await operator.click(
      await screen.findByRole('tab', { name: 'Request simulation' })
    )
    await operator.click(screen.getByRole('button', { name: 'Run simulation' }))
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(
        '/api/models/parameter-policy/simulate',
        expect.objectContaining({
          draft: expect.objectContaining({
            users: report.draft.users,
            channels: {
              '7': {
                policy_version: 2,
                channel_type: 1,
                upstream_model: 'upstream',
                parameter_capabilities: {
                  defaults: {
                    temperature: {
                      max: 1,
                      participate_in_selection: true,
                      selection_path: 'source.temperature',
                    },
                  },
                  rules: [],
                },
                param_override: {
                  operations: [
                    { mode: 'clamp', path: 'temperature', min: 0, max: 0.9 },
                  ],
                },
              },
            },
          }),
        })
      )
    )
  })

  it('requires backup, rollout readiness and behavior review, and keeps a rejected publication open', async () => {
    const report = migration()
    const { operator, post, onClose } = renderPolicy(report)
    post.mockResolvedValue({
      data: { success: false, message: 'Revision changed' },
    })
    await operator.click(
      await screen.findByRole('button', { name: 'Publish V2' })
    )
    const confirm = within(
      await screen.findByRole('alertdialog', { name: 'Publish V2' })
    )
    const publish = confirm.getByRole('button', { name: 'Continue' })
    expect(publish).toBeDisabled()
    for (const checkbox of confirm.getAllByRole('checkbox')) {
      await operator.click(checkbox)
    }
    expect(publish).toBeEnabled()
    await operator.click(publish)
    expect(await screen.findByText('Revision changed')).toBeVisible()
    expect(onClose).not.toHaveBeenCalled()
    expect(post).toHaveBeenCalledExactlyOnceWith(
      '/api/models/parameter-policy/publish',
      {
        draft: report.draft,
        expected_revision: '',
        reviewed: true,
        backup_verified: true,
        nodes_ready: true,
      }
    )
  })
})

it('edits published model rules in place and never routes a V2 change through the base save', async () => {
  const report = migration()
  report.sources.user_id = 0
  report.draft.user_id = 0
  report.sources.active_revision = 'live'
  report.active = {
    ...report.draft,
    revision: 'live',
    model: {
      ...report.draft.model,
      parameter_capabilities: { defaults: { temperature: { max: 0.75 } } },
    },
  }
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: report } })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: { groups: [] } } })
  const save = vi.fn()
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RequestPolicyEditor
        policy={{
          model: 'public',
          parameter_capabilities: { defaults: { temperature: { max: 2 } } },
        }}
        modelName='public'
        onSave={save}
        onDirtyChange={vi.fn()}
      />
    </QueryClientProvider>
  )
  expect(await screen.findByText('V2')).toBeVisible()
  expect(screen.getByRole('table')).toHaveTextContent('0.75')
  expect(
    screen.queryByRole('button', { name: 'Parameter policy V2' })
  ).toBeNull()
  await user.click(screen.getByRole('row', { name: /temperature/ }))
  const editor = within(await screen.findByRole('dialog'))
  expect(editor.queryByText('On violation')).toBeNull()
  fireEvent.change(editor.getByRole('spinbutton', { name: 'Maximum' }), {
    target: { value: '0.25' },
  })
  await user.click(editor.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(screen.getByRole('table')).toHaveTextContent('0.25')
  await user.click(screen.getByRole('button', { name: 'Request simulation' }))
  await user.click(
    await screen.findByRole('button', { name: 'Run simulation' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/models/parameter-policy/simulate',
      expect.objectContaining({
        draft: expect.objectContaining({
          revision: 'live',
          channels: report.draft.channels,
          model: expect.objectContaining({
            parameter_capabilities: expect.objectContaining({
              defaults: { temperature: { max: 0.25 } },
            }),
          }),
        }),
      })
    )
  )
  expect(get).toHaveBeenCalledTimes(1)
  expect(save).not.toHaveBeenCalled()
  expect(post).toHaveBeenCalledTimes(1)
})

it('inherits the model release and only stages the selected user and group for a user publication', async () => {
  const own = migration()
  const global = migration()
  global.sources.user_id = 0
  global.sources.active_revision = 'model-release'
  global.draft.user_id = 0
  global.active = {
    ...global.draft,
    revision: 'model-release',
    users: {
      '42': [
        {
          ...global.draft.users['42'][0],
          revision: 'old',
          parameter_capabilities: { defaults: { temperature: { max: 0.5 } } },
        },
      ],
      '43': global.draft.users['42'],
    },
  }
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({ data: { success: true, data: own } })
    .mockResolvedValueOnce({ data: { success: true, data: global } })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: { groups: [] } } })
  const save = vi.fn()
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RequestPolicyEditor
        policy={{ model: 'public' }}
        modelName='public'
        userScope={{ userId: 42, group: 'vip' }}
        onSave={save}
        onDirtyChange={vi.fn()}
      />
    </QueryClientProvider>
  )
  expect(await screen.findByText('V2')).toBeVisible()
  expect(screen.getByRole('table')).toHaveTextContent('0.5')
  expect(get).toHaveBeenNthCalledWith(
    1,
    '/api/models/parameter-policy/migration',
    { params: { model: 'public', user_id: 42 } }
  )
  await user.click(
    screen.getByRole('button', { name: 'Request Body Override' })
  )
  await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
  const input = screen.getByRole('textbox', { name: 'Request Body Override' })
  fireEvent.input(input, { target: { value: '{"model":"blocked"}' } })
  await user.click(screen.getByRole('button', { name: 'Review and publish' }))
  expect(
    await screen.findByText(
      'This policy cannot change routing or identity fields.'
    )
  ).toBeVisible()
  expect(post).not.toHaveBeenCalled()
  fireEvent.input(input, {
    target: { value: '{"temperature":0,"store":false}' },
  })
  await user.click(screen.getByRole('button', { name: 'Request simulation' }))
  await user.click(
    await screen.findByRole('button', { name: 'Run simulation' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/models/parameter-policy/simulate',
      expect.objectContaining({
        user_id: 42,
        group: 'vip',
        draft: expect.objectContaining({
          user_id: 42,
          users: {
            '42': [
              expect.objectContaining({
                revision: 'tuple-v1',
                routing_group: 'vip',
                param_override: { temperature: 0, store: false },
              }),
            ],
          },
        }),
      })
    )
  )
  expect(save).not.toHaveBeenCalled()
})

it('previews V1 until publication and keeps the published body out of header updates', async () => {
  const user = userEvent.setup()
  const base = {
    model: 'public',
    policy_version: 1,
    param_override: { temperature: 0 },
  }
  const report = migration()
  report.sources.user_id = 0
  report.sources.model = base
  report.draft.user_id = 0
  report.draft.model = {
    model: 'public',
    policy_version: 2,
    param_override: { temperature: 0 },
  }
  const revised = { temperature: 0.85, store: false }
  const active = {
    ...report.draft,
    revision: 'new',
    model: { ...report.draft.model, param_override: revised },
  }
  const next = {
    ...report,
    active,
    sources: { ...report.sources, active_revision: 'new' },
  }
  vi.spyOn(api, 'get')
    .mockResolvedValueOnce({ data: { success: true, data: report } })
    .mockResolvedValue({ data: { success: true, data: next } })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: { revision: 'new' } } })
  const save = vi.fn().mockResolvedValue(undefined)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <RequestPolicyEditor
        policy={base}
        modelName='public'
        onSave={save}
        onDirtyChange={vi.fn()}
      />
    </QueryClientProvider>
  )
  expect(await screen.findByText('V1')).toBeVisible()
  await user.click(
    screen.getByRole('button', { name: 'Request Body Override' })
  )
  expect(screen.getByRole('table')).toHaveTextContent('temperature')
  await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
  expect(screen.getByText('V2 draft')).toBeVisible()
  fireEvent.input(
    screen.getByRole('textbox', { name: 'Request Body Override' }),
    { target: { value: JSON.stringify(revised) } }
  )
  await user.click(screen.getByRole('button', { name: 'Review and publish' }))
  await user.click(await screen.findByRole('button', { name: 'Publish V2' }))
  const confirm = within(await screen.findByRole('alertdialog'))
  expect(post).not.toHaveBeenCalled()
  for (const box of confirm.getAllByRole('checkbox')) await user.click(box)
  await user.click(confirm.getByRole('button', { name: 'Continue' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(post).toHaveBeenCalledWith(
    '/api/models/parameter-policy/publish',
    expect.objectContaining({
      expected_revision: '',
      draft: expect.objectContaining({
        model: expect.objectContaining({
          policy_version: 2,
          param_override: revised,
        }),
      }),
    })
  )
  expect(await screen.findByText('V2')).toBeVisible()
  expect(screen.getByRole('table')).toHaveTextContent('0.85')
  expect(save).not.toHaveBeenCalled()
  await user.click(
    screen.getByRole('button', { name: 'Response Header Override' })
  )
  await user.click(screen.getByRole('button', { name: 'JSON Editor' }))
  fireEvent.input(
    screen.getByRole('textbox', { name: 'Response Header Override' }),
    { target: { value: '{"X-Region":"test"}' } }
  )
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({
        ...base,
        response_header_override: { 'X-Region': 'test' },
      })
    )
  )
  expect(post).toHaveBeenCalledTimes(1)
  client.clear()
})
