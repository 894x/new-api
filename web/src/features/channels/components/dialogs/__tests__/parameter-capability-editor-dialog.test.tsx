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
  onSave: (value: string) => void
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

  test('saves a media conversion selected in the capability form', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"messages.*.content.*.image_url":{"supported":true}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    const { getByRole, getByLabelText } = await import('@testing-library/dom')
    const trigger = getByLabelText(document.body, 'Input conversion')
    await act(async () => trigger.click())
    await act(async () =>
      getByRole(document.body, 'option', {
        name: 'Image URL to Base64',
      }).click()
    )
    expect(trigger.textContent).toContain('Image URL to Base64')
    await act(async () => findButton('Save')?.click())
    expect(saved).toHaveLength(1)
    expect(
      JSON.parse(saved[0]).defaults['messages.*.content.*.image_url'].transform
    ).toBe('image_url_to_base64')
  })

  test('selects an image format and explains first-frame conversion before saving', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft('{"defaults":{"messages.*.content.*.image_url":{}}}')
    await act(async () => findButton('Capabilities')?.click())
    const { getByRole, getByLabelText, getByText } =
      await import('@testing-library/dom')
    const trigger = getByLabelText(document.body, 'Input conversion')
    await act(async () => trigger.click())
    for (const format of [
      'JPEG',
      'PNG',
      'GIF',
      'WebP',
      'BMP',
      'HEIC',
      'HEIF',
    ]) {
      expect(
        getByRole(document.body, 'option', {
          name: `Convert image to ${format}`,
        })
      ).toBeDefined()
    }
    await act(async () =>
      getByRole(document.body, 'option', {
        name: 'Convert image to WebP',
      }).click()
    )
    expect(trigger.textContent).toContain('Convert image to WebP')
    expect(getByText(document.body, /first animation frame/)).toBeDefined()
    await act(async () => findButton('Save')?.click())
    expect(
      JSON.parse(saved[0]).defaults['messages.*.content.*.image_url'].transform
    ).toBe('image_to_webp')
  })

  test('saves selected image formats as MIME types alongside the fallback', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"image_url":{"transform":"image_to_jpeg","accepted_formats":["image/jpeg"]}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    const { getByRole, queryByRole } = await import('@testing-library/dom')
    const { default: userEvent } = await import('@testing-library/user-event')
    const user = userEvent.setup({ document })
    const input = getByRole(document.body, 'combobox', {
      name: 'Accepted image formats',
    })
    for (const format of ['PNG', 'WebP']) {
      if (!queryByRole(document.body, 'option', { name: format })) {
        await act(async () => user.click(input))
      }
      await act(async () =>
        user.click(getByRole(document.body, 'option', { name: format }))
      )
    }
    await act(async () => user.keyboard('{Escape}'))
    await act(async () => findButton('Save')?.click())
    expect(JSON.parse(saved[0]).defaults.image_url).toEqual({
      transform: 'image_to_jpeg',
      accepted_formats: ['image/jpeg', 'image/png', 'image/webp'],
    })
  })

  test('removes accepted formats when switching off image conversion', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"messages.*.content.*.image_url":{"transform":"image_to_jpeg","accepted_formats":["image/png"]}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    const { getByRole, getByLabelText, queryByLabelText } =
      await import('@testing-library/dom')
    await act(async () =>
      getByLabelText(document.body, 'Input conversion').click()
    )
    await act(async () =>
      getByRole(document.body, 'option', { name: 'No conversion' }).click()
    )
    expect(queryByLabelText(document.body, 'Accepted image formats')).toBeNull()
    await act(async () => findButton('Save')?.click())
    expect(
      JSON.parse(saved[0]).defaults['messages.*.content.*.image_url']
    ).toEqual({ transform: 'none' })
  })

  test('prevents conflicting video delivery and image conversion on a shared source field', async () => {
    rendered = await renderDialog(() => {})
    await enterJsonDraft(
      '{"defaults":{"messages.*.content.*.source":{"transform":"image_to_png"}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    expect(findButton('Configure video delivery')).toBeUndefined()
    const { getByRole, getByLabelText } = await import('@testing-library/dom')
    const trigger = getByLabelText(document.body, 'Input conversion')
    await act(async () => trigger.click())
    await act(async () =>
      getByRole(document.body, 'option', { name: 'No conversion' }).click()
    )
    const configure = findButton('Configure video delivery')
    assert.ok(configure)
    await act(async () => configure.click())
    await act(async () => trigger.click())
    expect(
      getByRole(document.body, 'option', {
        name: 'Convert image to PNG',
      }).getAttribute('aria-disabled')
    ).toBe('true')
  })

  test('configures required and non-empty fields and saves them through the form', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"messages.*.content.*.video_url.url":{"on_violation":"drop"}}}'
    )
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
    expect(
      JSON.parse(saved[0]).defaults['messages.*.content.*.video_url.url']
    ).toMatchObject({ required: true, non_empty: true, on_violation: 'reject' })
  })

  test('configures video delivery for a Messages source and saves the decoded byte limit', async () => {
    const saved: string[] = []
    rendered = await renderDialog((value) => saved.push(value))
    await enterJsonDraft(
      '{"defaults":{"messages.*.content.*.source":{"supported":true}}}'
    )
    await act(async () => findButton('Capabilities')?.click())
    const { fireEvent, getByRole } = await import('@testing-library/dom')
    await act(async () =>
      getByRole(document.body, 'button', {
        name: 'Configure video delivery',
      }).click()
    )
    const bytes = getByRole<HTMLInputElement>(document.body, 'spinbutton', {
      name: 'Base64 maximum bytes',
    })
    await act(async () => {
      fireEvent.change(bytes, { target: { value: '10485760' } })
    })
    await act(async () => findButton('Save')?.click())
    expect(saved).toHaveLength(1)
    expect(
      JSON.parse(saved[0]).defaults['messages.*.content.*.source']
    ).toEqual({
      supported: true,
      participate_in_selection: true,
      media: {
        kind: 'video',
        formats: { base64: { max_media_bytes: 10485760 } },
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
