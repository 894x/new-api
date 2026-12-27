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
import { describe, expect, it } from 'vitest'

import type { ParameterCapabilityConfig } from '../../types'
import {
  evaluateParameterCapabilities,
  parseParameterCapabilityConfigStrict,
  REQUEST_BODY_SIZE_CAPABILITY,
  resolveParameterCapabilities,
  stringifyParameterCapabilityConfig,
  validateParameterCapabilityConfig,
} from '../parameter-capabilities'

describe('parameter capability resolution', () => {
  it('limits V2 image and video inputs to explicit support in every scope and rule', () => {
    for (const scope of ['model', 'user', 'channel'] as const) {
      const config: ParameterCapabilityConfig = {
        defaults: {
          '$request.image_input': { supported: true },
          '$request.video_input': { supported: false },
          'metadata.source': { required: true },
          'input.*.content.*.audio_url': { non_empty: true },
          resolution: { allowed_values: ['1080p'] },
        },
        rules: [
          {
            selector: { type: 'exact', value: 'model' },
            parameters: {
              'messages.*.content.*.image_url.url': { supported: false },
              'contents.*.parts.*.inlineData': { supported: true },
            },
          },
        ],
      }
      expect(validateParameterCapabilityConfig(config, false, scope)).toEqual(
        []
      )
      const invalid: ParameterCapabilityConfig = {
        defaults: {
          '$request.image_input': {},
          '$request.video_input': {
            supported: false,
            participate_in_selection: false,
          },
          'messages.*.content.*.source': { supported: false, required: false },
          'contents.*.parts.*.file_data': { supported: true, non_empty: true },
          'nested.video_url.url': {
            media: { kind: 'video', formats: { url: { supported: true } } },
          },
          my_field: { media: { kind: 'video' } },
          image_urls: { supported: true, selection_path: 'images' },
          image_base64: { supported: true, required: true },
          start_frame: { non_empty: true },
          video_reference: { allowed_values: ['test'] },
        },
        rules: [
          {
            selector: { type: 'pattern', value: '*' },
            parameters: { input_image: { max: 2 } },
          },
        ],
      }
      expect(
        validateParameterCapabilityConfig(invalid, false, scope).map(
          (error) => error.path
        )
      ).toEqual([...Object.keys(invalid.defaults ?? {}), 'input_image'])
    }
  })

  it('keeps legacy transformations in V1 and rejects them for each V2 scope', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        temperature: { max: 1, on_violation: 'clamp' },
        'messages.*.content.*.image_url': { transform: 'image_url_to_base64' },
        'messages.*.content.*.video_url': {
          media: { kind: 'video', conversions: { url_to_base64: false } },
        },
      },
    }
    expect(validateParameterCapabilityConfig(config)).toEqual([])
    for (const scope of ['model', 'user', 'channel'] as const) {
      const errors = validateParameterCapabilityConfig(
        config,
        scope === 'user',
        scope
      )
      expect(
        errors.filter((err) => err.code === 'invalid_policy_scope')
      ).toHaveLength(3)
    }
  })

  it('applies selection paths only to V2 channels and checks merged ranges for the selected vendor model', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        'generationConfig.temperature': {
          min: 0,
          participate_in_selection: true,
          selection_path: 'temperature',
        },
      },
      rules: [
        {
          selector: { type: 'pattern', value: 'vendor-*' },
          parameters: { 'generationConfig.temperature': { max: -1 } },
        },
      ],
    }
    const raw = JSON.stringify(config)
    expect(parseParameterCapabilityConfigStrict(raw).success).toBe(false)
    expect(parseParameterCapabilityConfigStrict(raw, 'channel').success).toBe(
      true
    )
    expect(
      validateParameterCapabilityConfig(config, false, 'model')
    ).toContainEqual(expect.objectContaining({ code: 'invalid_policy_scope' }))
    expect(
      validateParameterCapabilityConfig(config, false, 'channel', ['other'])
    ).toEqual([])
    expect(
      validateParameterCapabilityConfig(config, false, 'channel', ['vendor-a'])
    ).toContainEqual(
      expect.objectContaining({ code: 'inverted_range', scope: 'vendor-a' })
    )
  })
  it('distinguishes channel selection, final rewriting and pass-through', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        temperature: {
          max: 0.75,
          on_violation: 'clamp',
          participate_in_selection: true,
        },
        debug: { supported: false, on_violation: 'drop' },
        [REQUEST_BODY_SIZE_CAPABILITY]: {
          max: 10,
          participate_in_selection: true,
        },
      },
    }
    const input = { temperature: 1, debug: false }
    const selection = evaluateParameterCapabilities(
      config,
      'm',
      input,
      11,
      'selection'
    )
    expect(selection.compatible).toBe(false)
    expect(selection.request).toEqual(input)
    expect(selection.evaluations.map((item) => item.parameter)).toEqual([
      REQUEST_BODY_SIZE_CAPABILITY,
      'temperature',
    ])
    const final = evaluateParameterCapabilities(config, 'm', input, 11, 'final')
    expect(final.compatible).toBe(true)
    expect(final.request).toEqual({ temperature: 0.75 })
    const passthrough = evaluateParameterCapabilities(
      config,
      'm',
      input,
      11,
      'passthrough'
    )
    expect(passthrough.compatible).toBe(false)
    expect(passthrough.request).toEqual(input)
    expect(passthrough.evaluations.map((item) => item.parameter)).toEqual([
      'debug',
      'temperature',
    ])
  })

  it('round-trips required and non-empty rules and rejects nonboolean flags', () => {
    const config = {
      defaults: {
        'messages.*.content.*.video_url.url': {
          required: true,
          non_empty: true,
          participate_in_selection: true,
        },
      },
      rules: [],
    }
    expect(
      parseParameterCapabilityConfigStrict(JSON.stringify(config))
    ).toEqual({
      success: true,
      config,
    })
    expect(
      parseParameterCapabilityConfigStrict(
        '{"defaults":{"value":{"required":"true"}}}'
      ).success
    ).toBe(false)
  })

  it('rejects missing video URLs without requiring video on text blocks', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        'messages.*.content.*.video_url.url': {
          required: true,
          non_empty: true,
        },
      },
    }
    const result = evaluateParameterCapabilities(config, 'kimi-k3', {
      messages: [
        {
          content: [
            { type: 'text', text: 'hello' },
            { type: 'video_url', video_url: {} },
          ],
        },
      ],
    })
    expect(result.compatible).toBe(false)
    expect(result.evaluations).toEqual([
      {
        parameter: 'messages.0.content.1.video_url.url',
        status: 'rejected',
        reason: 'required',
      },
    ])
    expect(
      evaluateParameterCapabilities(config, 'kimi-k3', {
        messages: [{ content: [{ type: 'text', text: 'hello' }] }],
      }).compatible
    ).toBe(true)
    expect(
      evaluateParameterCapabilities(config, 'kimi-k3', { messages: [] })
        .compatible
    ).toBe(true)
  })

  it.each([null, '', ' \t\u0085', {}, []].map((value) => ({ value })))(
    'rejects empty value $value',
    ({ value }) => {
      const result = evaluateParameterCapabilities(
        { defaults: { value: { non_empty: true } } },
        'model',
        { value }
      )
      expect(result.compatible).toBe(false)
      expect(result.evaluations[0].reason).toBe('non_empty')
    }
  )

  it.each([0, false, { url: 'video' }, ['video']].map((value) => ({ value })))(
    'preserves nonempty value $value',
    ({ value }) => {
      const result = evaluateParameterCapabilities(
        { defaults: { value: { non_empty: true } } },
        'model',
        { value }
      )
      expect(result.compatible).toBe(true)
      expect(result.request).toEqual({ value })
    }
  )

  it('keeps presence checks optional and allows exact models to override them', () => {
    const config: ParameterCapabilityConfig = {
      defaults: { value: { required: true, non_empty: true } },
      rules: [
        {
          selector: { type: 'exact', value: 'optional' },
          parameters: { value: { required: false, non_empty: false } },
        },
      ],
    }
    expect(evaluateParameterCapabilities(config, 'model', {}).compatible).toBe(
      false
    )
    expect(
      evaluateParameterCapabilities(config, 'optional', {}).compatible
    ).toBe(true)
    expect(
      evaluateParameterCapabilities(config, 'optional', { value: null })
        .compatible
    ).toBe(true)
    expect(
      evaluateParameterCapabilities(
        { defaults: { value: { non_empty: true } } },
        'model',
        {}
      ).compatible
    ).toBe(true)
    expect(
      validateParameterCapabilityConfig({
        defaults: { value: { required: true, on_violation: 'drop' } },
      })
    ).toContainEqual({
      code: 'invalid_presence_constraints',
      scope: 'Channel default',
      path: 'value',
    })
  })

  it('accepts Messages video source limits and leaves image sources out of video previews', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        'messages.*.content.*.source': {
          supported: true,
          participate_in_selection: true,
          media: {
            kind: 'video',
            formats: {
              url: { supported: false },
              base64: { supported: true, max_media_bytes: 10485760 },
            },
            conversions: { url_to_base64: true },
          },
        },
      },
    }
    expect(validateParameterCapabilityConfig(config)).toEqual([])
    const result = evaluateParameterCapabilities(config, 'video-model', {
      messages: [
        {
          content: [
            {
              type: 'image',
              source: { type: 'url', url: 'https://example.test/image' },
            },
            {
              type: 'video',
              source: { type: 'url', url: 'https://example.test/video' },
            },
          ],
        },
      ],
    })
    expect(result.evaluations).toEqual([
      {
        parameter: 'messages.0.content.1.source',
        status: 'pending',
        reason: 'media_validation_required',
      },
    ])
  })

  it('round-trips all built-in media conversions and lets exact models disable inherited conversion', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        image_url: { transform: 'image_url_to_base64' },
        audio_url: { transform: 'audio_url_to_base64' },
        video_url: { transform: 'video_url_to_base64' },
      },
      rules: [
        {
          selector: { type: 'exact', value: 'native' },
          parameters: { image_url: { transform: 'none' } },
        },
      ],
    }
    expect(
      parseParameterCapabilityConfigStrict(
        stringifyParameterCapabilityConfig(config)
      )
    ).toEqual({ success: true, config })
    expect(
      resolveParameterCapabilities(config, 'native').image_url.capability
        .transform
    ).toBe('none')
    expect(
      resolveParameterCapabilities(config, 'other').image_url.capability
        .transform
    ).toBe('image_url_to_base64')
  })

  it('marks remote media as pending without fetching or pretending to encode in the preview', () => {
    const input = { image_url: { url: 'https://media.test/a', detail: 'high' } }
    const result = evaluateParameterCapabilities(
      { defaults: { image_url: { transform: 'image_url_to_base64' } } },
      'model',
      input
    )
    expect(result.request).toEqual(input)
    expect(result.evaluations).toEqual([
      {
        parameter: 'image_url',
        status: 'pending',
        reason: 'media_download_required',
      },
    ])
  })

  it('previews URL and inline image conversion without fetching or changing the input', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        'content.*.image_url': { transform: 'image_to_heic' },
        'content.*.source': { transform: 'image_to_png' },
        'parts.*.inlineData': { transform: 'image_to_webp', required: true },
      },
      rules: [],
    }
    expect(
      parseParameterCapabilityConfigStrict(
        stringifyParameterCapabilityConfig(config)
      )
    ).toEqual({ success: true, config })
    const input = {
      parts: [
        { inlineData: { mimeType: 'video/mp4', data: 'AAAA' } },
        { inlineData: { mimeType: 'image/png', data: 'AAAA' } },
        { text: 'hello' },
      ],
      content: [
        { image_url: 'data:image/gif;base64,AAAA' },
        { image_url: { url: 'https://media.test/a' } },
        {
          type: 'document',
          source: { type: 'url', url: 'https://media.test/b' },
        },
        {
          type: 'image',
          source: { type: 'base64', media_type: 'image/webp', data: 'AAAA' },
        },
      ],
    }
    const result = evaluateParameterCapabilities(config, 'model', input)
    expect(result.request).toEqual(input)
    expect(result.evaluations).toEqual(
      [
        'content.0.image_url',
        'content.1.image_url',
        'content.3.source',
        'parts.1.inlineData',
      ].map((parameter) => ({
        parameter,
        status: 'pending',
        reason: 'image_conversion_required',
      }))
    )
    expect(
      parseParameterCapabilityConfigStrict(
        '{"defaults":{"image_url":{"transform":"image_to_svg"}}}'
      ).success
    ).toBe(false)
  })

  it('keeps accepted formats with their fallback and clears them for a replacement transform', () => {
    const formats = ['image/jpeg', 'image/png', 'image/webp']
    const config: ParameterCapabilityConfig = {
      defaults: {
        image_url: { transform: 'image_to_jpeg', accepted_formats: formats },
      },
      rules: [
        {
          selector: { type: 'pattern', value: 'model-*' },
          parameters: { image_url: { required: true } },
        },
        {
          selector: { type: 'exact', value: 'model-png' },
          parameters: { image_url: { transform: 'image_to_png' } },
        },
      ],
    }
    expect(
      parseParameterCapabilityConfigStrict(
        stringifyParameterCapabilityConfig(config)
      )
    ).toEqual({ success: true, config })
    expect(
      resolveParameterCapabilities(config, 'model-a').image_url.capability
        .accepted_formats
    ).toEqual(formats)
    expect(
      resolveParameterCapabilities(config, 'model-png').image_url.capability
        .accepted_formats
    ).toBeUndefined()
    for (const invalid of [
      { transform: 'none', accepted_formats: formats },
      { transform: 'image_url_to_base64', accepted_formats: formats },
      { transform: 'image_to_png', accepted_formats: ['image/svg+xml'] },
      {
        transform: 'image_to_png',
        accepted_formats: ['image/gif', 'image/gif'],
      },
      { transform: 'image_to_jpeg', accepted_formats: 'image/png' },
    ]) {
      expect(
        parseParameterCapabilityConfigStrict(
          JSON.stringify({ defaults: { image_url: invalid } })
        ).success
      ).toBe(false)
    }
  })

  it('rejects unknown transforms and conflicting numeric constraints', () => {
    expect(
      parseParameterCapabilityConfigStrict(
        '{"defaults":{"image_url":{"transform":"download"}}}'
      ).success
    ).toBe(false)
    expect(
      validateParameterCapabilityConfig({
        defaults: { image_url: { transform: 'image_url_to_base64', min: 0 } },
      })
    ).toEqual([
      {
        code: 'invalid_media_constraints',
        scope: 'Channel default',
        path: 'image_url',
      },
    ])
  })
  it('applies channel defaults, pattern rules, and exact rules in precedence order', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        temperature: { min: 0, max: 2, on_violation: 'reject' },
      },
      rules: [
        {
          selector: { type: 'exact', value: 'gpt-5-mini' },
          parameters: { temperature: { max: 1 } },
        },
        {
          selector: { type: 'pattern', value: 'gpt-5*' },
          parameters: { temperature: { on_violation: 'clamp' } },
        },
      ],
    }

    const resolved = resolveParameterCapabilities(config, 'gpt-5-mini')

    expect(resolved.temperature.capability).toEqual({
      min: 0,
      max: 1,
      on_violation: 'clamp',
    })
    expect(resolved.temperature.source).toBe('gpt-5-mini')
  })

  it('keeps explicit zero values and clamps only values outside the range', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        temperature: { min: 0, max: 1, on_violation: 'clamp' },
      },
    }

    const zero = evaluateParameterCapabilities(config, 'model-a', {
      temperature: 0,
    })
    const outOfRange = evaluateParameterCapabilities(config, 'model-a', {
      temperature: 1.5,
    })

    expect(zero.request).toEqual({ temperature: 0 })
    expect(zero.evaluations[0].status).toBe('compatible')
    expect(outOfRange.request).toEqual({ temperature: 1 })
    expect(outOfRange.evaluations[0].status).toBe('clamped')
  })

  it('drops unsupported parameters only when the configured action allows it', () => {
    const dropConfig: ParameterCapabilityConfig = {
      defaults: {
        top_k: { supported: false, on_violation: 'drop' },
      },
    }
    const rejectConfig: ParameterCapabilityConfig = {
      defaults: {
        top_k: { supported: false, on_violation: 'reject' },
      },
    }

    const dropped = evaluateParameterCapabilities(dropConfig, 'model-a', {
      model: 'model-a',
      top_k: 10,
    })
    const rejected = evaluateParameterCapabilities(rejectConfig, 'model-a', {
      top_k: 10,
    })

    expect(dropped.compatible).toBe(true)
    expect(dropped.request).toEqual({ model: 'model-a' })
    expect(rejected.compatible).toBe(false)
    expect(rejected.request).toEqual({ top_k: 10 })
  })

  it('evaluates every concrete value matched by an array wildcard path', () => {
    const result = evaluateParameterCapabilities(
      {
        defaults: {
          'messages.*.content.*.image_url': {
            supported: false,
            on_violation: 'reject',
          },
        },
      },
      'model-a',
      {
        messages: [
          { role: 'system', content: 'describe the image' },
          {
            role: 'user',
            content: [
              { type: 'text', text: 'what is this?' },
              { type: 'image_url', image_url: { url: 'example' } },
            ],
          },
        ],
      }
    )

    expect(result.compatible).toBe(false)
    expect(result.evaluations).toEqual([
      expect.objectContaining({
        parameter: 'messages.1.content.1.image_url',
        status: 'rejected',
      }),
    ])
  })

  it('drops every array entry matched by a wildcard path', () => {
    const result = evaluateParameterCapabilities(
      {
        defaults: {
          'tools.*': { supported: false, on_violation: 'drop' },
        },
      },
      'model-a',
      { tools: [{ name: 'a' }, { name: 'b' }, { name: 'c' }] }
    )

    expect(result.request).toEqual({ tools: [] })
    expect(result.evaluations).toHaveLength(3)
  })

  it('evaluates the exact request body byte size only when it participates in selection', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        [REQUEST_BODY_SIZE_CAPABILITY]: {
          max: 1024,
          on_violation: 'reject',
          participate_in_selection: true,
        },
      },
    }

    const accepted = evaluateParameterCapabilities(config, 'model-a', {}, 1024)
    const rejected = evaluateParameterCapabilities(config, 'model-a', {}, 1025)

    expect(accepted.compatible).toBe(true)
    expect(rejected.compatible).toBe(false)
    expect(rejected.evaluations).toEqual([
      expect.objectContaining({
        parameter: REQUEST_BODY_SIZE_CAPABILITY,
        status: 'rejected',
        from: 1025,
      }),
    ])

    const bodySizeCapability = config.defaults?.[REQUEST_BODY_SIZE_CAPABILITY]
    expect(bodySizeCapability).toBeDefined()
    if (!bodySizeCapability) {
      throw new Error('request body size capability missing')
    }
    bodySizeCapability.participate_in_selection = false
    expect(
      evaluateParameterCapabilities(config, 'model-a', {}, 2048).evaluations
    ).toEqual([])
  })
})

describe('parameter capability configuration validation', () => {
  it('rejects unsafe user actions on nested billing fields and contradictory presence rules', () => {
    const config: ParameterCapabilityConfig = {
      defaults: {
        'metadata.batch_size': { on_violation: 'drop' },
        'options.resolution': { on_violation: 'clamp', max: 2 },
        'config.quality': { transform: 'image_to_png' },
        notes: { supported: false, required: true },
      },
    }
    expect(
      validateParameterCapabilityConfig(config, true).map((error) => error.code)
    ).toEqual([
      'unsafe_billing_action',
      'unsafe_billing_action',
      'invalid_media_constraints',
      'unsupported_required',
    ])
  })

  it('keeps invalid JSON drafts distinguishable from an empty configuration', () => {
    expect(parseParameterCapabilityConfigStrict('{"defaults":')).toEqual({
      success: false,
      error: 'invalid_json',
    })
  })

  it('rejects JSON objects that do not match the capability configuration shape', () => {
    expect(
      parseParameterCapabilityConfigStrict(
        JSON.stringify({
          defaults: {
            temperature: { suported: false },
          },
        })
      )
    ).toEqual({
      success: false,
      error: 'invalid_schema',
    })
  })

  it('parses valid JSON without losing rule order or custom parameter paths', () => {
    const result = parseParameterCapabilityConfigStrict(
      JSON.stringify({
        defaults: {},
        rules: [
          {
            name: 'Kimi pattern',
            selector: { type: 'pattern', value: 'kimi-k3*' },
            parameters: {
              'thinking.type': {
                allowed_values: ['enabled'],
                on_violation: 'reject',
              },
            },
          },
          {
            name: 'Kimi exact',
            selector: { type: 'exact', value: 'kimi-k3' },
            parameters: {
              temperature: { supported: false, on_violation: 'reject' },
            },
          },
        ],
      })
    )

    expect(result).toEqual({
      success: true,
      config: {
        defaults: {},
        rules: [
          {
            name: 'Kimi pattern',
            selector: { type: 'pattern', value: 'kimi-k3*' },
            parameters: {
              'thinking.type': {
                allowed_values: ['enabled'],
                on_violation: 'reject',
              },
            },
          },
          {
            name: 'Kimi exact',
            selector: { type: 'exact', value: 'kimi-k3' },
            parameters: {
              temperature: { supported: false, on_violation: 'reject' },
            },
          },
        ],
      },
    })
  })

  it('accepts array wildcard paths and preserves channel-selection participation', () => {
    const result = parseParameterCapabilityConfigStrict(
      JSON.stringify({
        defaults: {
          'messages.*.content.*.image_url': {
            supported: false,
            participate_in_selection: true,
          },
        },
      })
    )

    expect(result).toEqual({
      success: true,
      config: {
        defaults: {
          'messages.*.content.*.image_url': {
            supported: false,
            participate_in_selection: true,
          },
        },
        rules: [],
      },
    })
    expect(
      validateParameterCapabilityConfig(
        result.success ? result.config : { defaults: {}, rules: [] }
      )
    ).toEqual([])
  })

  it('lets an exact rule disable inherited channel-selection participation', () => {
    const resolved = resolveParameterCapabilities(
      {
        defaults: {
          tools: { supported: false, participate_in_selection: true },
        },
        rules: [
          {
            selector: { type: 'exact', value: 'tool-model' },
            parameters: {
              tools: { participate_in_selection: false },
            },
          },
        ],
      },
      'tool-model'
    )

    expect(resolved.tools.capability.participate_in_selection).toBe(false)
  })

  it('rejects inverted ranges and clamp rules without a boundary', () => {
    const errors = validateParameterCapabilityConfig({
      defaults: {
        temperature: { min: 2, max: 1 },
        top_p: { on_violation: 'clamp' },
      },
    })

    expect(errors).toHaveLength(2)
  })

  it('accepts integer request body byte bounds and rejects unsupported actions', () => {
    expect(
      validateParameterCapabilityConfig({
        defaults: {
          [REQUEST_BODY_SIZE_CAPABILITY]: {
            min: 1024,
            max: 2048,
            on_violation: 'reject',
            participate_in_selection: true,
          },
        },
      })
    ).toEqual([])

    expect(
      validateParameterCapabilityConfig({
        defaults: {
          [REQUEST_BODY_SIZE_CAPABILITY]: {
            max: 1.5,
            on_violation: 'clamp',
          },
        },
      })
    ).toEqual([
      expect.objectContaining({
        code: 'invalid_request_body_size',
        path: REQUEST_BODY_SIZE_CAPABILITY,
      }),
    ])
  })

  it('requires billing-sensitive quantities to reject incompatible values', () => {
    const errors = validateParameterCapabilityConfig({
      defaults: {
        max_tokens: { max: 4096, on_violation: 'clamp' },
        'inferenceConfig.maxTokens': {
          supported: false,
          on_violation: 'drop',
        },
      },
    })

    expect(errors).toHaveLength(2)
    expect(errors).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          code: 'unsafe_billing_action',
          path: 'max_tokens',
        }),
        expect.objectContaining({
          code: 'unsafe_billing_action',
          path: 'inferenceConfig.maxTokens',
        }),
      ])
    )
  })

  it('omits an entirely empty configuration from channel settings', () => {
    expect(
      stringifyParameterCapabilityConfig({ defaults: {}, rules: [] })
    ).toBe('')
  })
})
