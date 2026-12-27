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
import assert from 'node:assert/strict'

import { Window } from 'happy-dom'
import { afterAll, afterEach, describe, expect, test } from 'vitest'

const domWindow = new Window()
const domGlobals = [
  'window',
  'document',
  'navigator',
  'HTMLElement',
  'HTMLButtonElement',
  'HTMLInputElement',
  'HTMLTextAreaElement',
  'Node',
  'Element',
  'Event',
  'CustomEvent',
  'MutationObserver',
  'ResizeObserver',
  'requestAnimationFrame',
  'cancelAnimationFrame',
  'getComputedStyle',
] as const

for (const key of domGlobals) {
  Object.defineProperty(globalThis, key, {
    configurable: true,
    value: domWindow[key],
  })
}
Object.defineProperty(domWindow.Element.prototype, 'getAnimations', {
  configurable: true,
  value: () => [],
})

const { QueryClient, QueryClientProvider } =
  await import('@tanstack/react-query')
const { doubao } = await import('../../../lib/__tests__/doubao-templates')
const { act } = await import('react')
const { createRoot } = await import('react-dom/client')
const i18next = (await import('i18next')).default
const { initReactI18next } = await import('react-i18next')
await i18next.use(initReactI18next).init({
  lng: 'en',
  resources: {
    en: {
      translation: {
        'JSON Editor': 'JSON Editor',
        'Model Parameter Capabilities JSON':
          'Model Parameter Capabilities JSON',
        Save: 'Save',
      },
    },
  },
})
const { ParameterCapabilityEditorDialog } =
  await import('../parameter-capability-editor-dialog')
const reactTestGlobals = globalThis as typeof globalThis & {
  IS_REACT_ACT_ENVIRONMENT?: boolean
}
reactTestGlobals.IS_REACT_ACT_ENVIRONMENT = true

type RenderedDialog = {
  container: HTMLDivElement
  root: ReturnType<typeof createRoot>
}

async function renderDialog(
  onSave: (value: string) => void,
  policyScope?: 'model' | 'user' | 'channel'
): Promise<RenderedDialog> {
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  })
  client.setQueryData(['parameter-capability-templates'], [doubao])

  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <ParameterCapabilityEditorDialog
          open
          policyScope={policyScope}
          value=''
          models={['kimi-k3']}
          paramOverrideConfigured={false}
          onOpenChange={() => undefined}
          onSave={onSave}
        />
      </QueryClientProvider>
    )
  })

  return { container, root }
}

function findButton(label: string): HTMLButtonElement | undefined {
  return [...document.querySelectorAll('button')].find(
    (button) => button.textContent?.trim() === label
  )
}

async function enterJsonDraft(value: string): Promise<HTMLTextAreaElement> {
  const jsonTab = findButton('JSON Editor')
  assert.ok(jsonTab)
  await act(async () => jsonTab.click())

  const textarea = document.querySelector<HTMLTextAreaElement>(
    'textarea[aria-label="Model Parameter Capabilities JSON"]'
  )
  assert.ok(textarea)
  await act(async () => {
    textarea.value = value
    textarea.dispatchEvent(new Event('input', { bubbles: true }))
  })
  return textarea
}

describe('ParameterCapabilityEditorDialog JSON editing', () => {
  let rendered: RenderedDialog | undefined

  afterEach(async () => {
    if (rendered) {
      await act(async () => rendered?.root.unmount())
      rendered.container.remove()
      rendered = undefined
    }
  })

  afterAll(() => {
    domWindow.close()
  })

  test('V2 offers one support selector for each media input and removes inherited entries', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value), 'channel')
    const { getByRole, getByLabelText, queryByLabelText } =
      await import('@testing-library/dom')
    expect(findButton('messages.*.content.*.image_url')).toBeUndefined()
    expect(findButton('messages.*.content.*.video_url')).toBeUndefined()
    expect(findButton('messages.*.content.*.input_audio')).toBeDefined()
    for (const [name, status] of [
      ['Image input', 'Unsupported'],
      ['Video input', 'Supported'],
      ['Video input', 'Inherit'],
    ]) {
      await act(async () =>
        getByRole(document.body, 'button', { name }).click()
      )
      for (const label of [
        'Selection path',
        'Channel selection',
        'Required parameter',
        'Allowed values',
        'Maximum',
        'Input conversion',
      ]) {
        expect(queryByLabelText(document.body, label)).toBeNull()
      }
      await act(async () =>
        getByLabelText(document.body, 'Support status').click()
      )
      await act(async () =>
        getByRole(document.body, 'option', { name: status }).click()
      )
    }
    await act(async () => findButton('Save')?.click())
    expect(JSON.parse(saved[0]).defaults).toEqual({
      '$request.image_input': { supported: false },
    })
  })

  test('blocks advanced image constraints in V2 JSON without changing the draft', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value), 'model')
    const raw =
      '{"defaults":{"custom.image_url":{"supported":true,"required":false}}}'
    const textarea = await enterJsonDraft(raw)
    await act(async () => findButton('Save')?.click())
    expect(saved).toEqual([])
    expect(textarea.value).toBe(raw)
  })

  test('saves an applied built-in template through the channel editor', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await act(async () => findButton('Built-in templates')?.click())
    expect(findButton('Apply template')).toBeDefined()
    await act(async () => findButton('Apply template')?.click())
    expect(saved).toEqual([])
    await act(async () => findButton('Save')?.click())
    expect(saved).toHaveLength(1)
    const config = JSON.parse(saved[0])
    expect(config.rules[0].selector.value).toBe('doubao-seedance-2-0-260128')
    expect(config.rules[0].parameters.duration.allowed_values).toContain('-1')
  })

  test('the JSON editor fills the tab above the help and validation messages', async () => {
    rendered = await renderDialog(() => undefined)
    const textarea = await enterJsonDraft('{"defaults":')
    const panel = textarea.closest('[role="tabpanel"]')
    const editor = textarea.closest('[data-slot="json-code-editor"]')
    const body = textarea.closest('[data-slot="json-code-editor-body"]')

    expect(panel).toHaveClass('flex', 'flex-col', 'min-h-0', 'overflow-auto')
    expect(editor).toHaveClass('flex', 'flex-col', 'flex-1', 'min-h-40')
    expect(body).toHaveClass('min-h-0', 'flex-1')
    expect(panel).toHaveTextContent('Invalid JSON')
    expect(textarea).toHaveAttribute('aria-invalid', 'true')
  })

  test('saves a valid JSON draft through the JSON editor tab', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"rules":[{"selector":{"type":"exact","value":"kimi-k3"},"parameters":{"temperature":{"supported":false,"on_violation":"reject"}}}]}'
    )

    const saveButton = findButton('Save')
    assert.ok(saveButton)
    await act(async () => saveButton.click())

    assert.equal(saved.length, 1)
    assert.deepEqual(JSON.parse(saved[0]), {
      defaults: {},
      rules: [
        {
          selector: { type: 'exact', value: 'kimi-k3' },
          parameters: {
            temperature: {
              supported: false,
              on_violation: 'reject',
            },
          },
        },
      ],
    })
  })

  test('blocks invalid JSON without discarding the draft', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    const textarea = await enterJsonDraft('{"defaults":')

    const saveButton = findButton('Save')
    assert.ok(saveButton)
    await act(async () => saveButton.click())

    assert.deepEqual(saved, [])
    assert.equal(textarea.value, '{"defaults":')
  })

  test('keeps existing V1 image conversion and video delivery intact when support changes', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    const defaults = {
      image_url: {
        transform: 'image_to_jpeg',
        accepted_formats: ['image/png'],
      },
      'messages.*.content.*.source': {
        supported: true,
        participate_in_selection: false,
        media: {
          kind: 'video',
          formats: { base64: { max_media_bytes: 10485760 } },
          conversions: { url_to_base64: true },
        },
      },
    }
    await enterJsonDraft(JSON.stringify({ defaults }))
    await act(async () => findButton('Capabilities')?.click())
    const { getByRole, getByLabelText, queryByLabelText, getByText } =
      await import('@testing-library/dom')
    expect(queryByLabelText(document.body, 'Input conversion')).toBeNull()
    expect(queryByLabelText(document.body, 'Accepted image formats')).toBeNull()
    expect(getByText(document.body, /V1 media settings/)).toBeDefined()
    await act(async () => findButton('messages.*.content.*.source')?.click())
    expect(findButton('Configure video delivery')).toBeUndefined()
    expect(queryByLabelText(document.body, 'Base64 maximum bytes')).toBeNull()
    await act(async () =>
      getByLabelText(document.body, 'Support status').click()
    )
    await act(async () =>
      getByRole(document.body, 'option', { name: 'Unsupported' }).click()
    )
    await act(async () => findButton('Save')?.click())
    expect(JSON.parse(saved[0]).defaults).toEqual({
      ...defaults,
      'messages.*.content.*.source': {
        ...defaults['messages.*.content.*.source'],
        supported: false,
      },
    })
  })

  test('keeps the V1 audio conversion selector without offering image or video conversions', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"messages.*.content.*.audio_url":{"supported":true}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    const { getByLabelText, getByRole, queryByRole } =
      await import('@testing-library/dom')
    const trigger = getByLabelText(document.body, 'Input conversion')
    await act(async () => trigger.click())
    expect(
      queryByRole(document.body, 'option', {
        name: /Image URL|Video URL|Convert image/,
      })
    ).toBeNull()
    await act(async () =>
      getByRole(document.body, 'option', {
        name: 'Audio URL to Base64',
      }).click()
    )
    await act(async () => findButton('Save')?.click())
    expect(
      JSON.parse(saved[0]).defaults['messages.*.content.*.audio_url'].transform
    ).toBe('audio_url_to_base64')
  })

  test('configures required and non-empty fields for ordinary parameters', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft('{"defaults":{"prompt":{"on_violation":"drop"}}}')
    await act(async () => findButton('Capabilities')?.click())
    const { getByRole, getByLabelText } = await import('@testing-library/dom')
    for (const label of ['Required parameter', 'Non-empty value']) {
      const trigger = getByLabelText(document.body, label)
      await act(async () => trigger.click())
      await act(async () =>
        getByRole(document.body, 'option', { name: /^Enabled$/ }).click()
      )
      expect(trigger.textContent).toContain('Enabled')
    }
    await act(async () => findButton('Save')?.click())
    expect(saved).toHaveLength(1)
    expect(JSON.parse(saved[0]).defaults.prompt).toMatchObject({
      required: true,
      non_empty: true,
      on_violation: 'reject',
    })
  })

  test('opts new V1 channel support constraints into selection without writing virtual keys', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    const { getByRole, getByLabelText } = await import('@testing-library/dom')
    await act(async () => findButton('messages.*.content.*.video_url')?.click())
    await act(async () =>
      getByLabelText(document.body, 'Support status').click()
    )
    await act(async () =>
      getByRole(document.body, 'option', { name: 'Unsupported' }).click()
    )
    await act(async () => findButton('Save')?.click())
    expect(JSON.parse(saved[0]).defaults).toEqual({
      'messages.*.content.*.video_url': {
        supported: false,
        participate_in_selection: true,
      },
    })
  })

  test('shows request body size as an integer selection-only constraint', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"$request.body_size_bytes":{"max":1024,"on_violation":"reject","participate_in_selection":true}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    const { getByLabelText, getByRole, queryByLabelText } =
      await import('@testing-library/dom')

    assert.equal(queryByLabelText(document.body, 'Input conversion'), null)
    assert.equal(queryByLabelText(document.body, 'Support status'), null)
    assert.equal(queryByLabelText(document.body, 'Allowed values'), null)
    assert.equal(
      getByLabelText<HTMLInputElement>(document.body, 'Maximum').step,
      '1'
    )

    const action = getByLabelText(document.body, 'On violation')
    await act(async () => action.click())
    assert.equal(
      getByRole(document.body, 'option', {
        name: 'Drop parameter',
      }).getAttribute('aria-disabled'),
      'true'
    )
    assert.equal(
      getByRole(document.body, 'option', {
        name: 'Clamp to range',
      }).getAttribute('aria-disabled'),
      'true'
    )
  })
})
