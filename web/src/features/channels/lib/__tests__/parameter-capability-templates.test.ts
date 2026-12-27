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

import type { ParameterCapabilityTemplate } from '../../types'
import {
  evaluateParameterCapabilities,
  resolveParameterCapabilities,
} from '../parameter-capabilities'
import {
  applyParameterCapabilityTemplate,
  rankParameterCapabilityTemplates,
} from '../parameter-capability-templates'
import { doubao } from './doubao-templates'

const templates: ParameterCapabilityTemplate[] = doubao.templates

describe('Seedance capability templates', () => {
  it('applies only media support from a template and preserves pre-existing V1 delivery settings', () => {
    const template: ParameterCapabilityTemplate = {
      name: 'Legacy preset',
      model: 'example',
      parameters: {
        image_url: {
          supported: false,
          transform: 'image_url_to_base64',
          required: true,
        },
        video_url: { media: { kind: 'video' } },
        audio_url: { transform: 'audio_url_to_base64' },
        temperature: { max: 0.5 },
      },
    }
    const config = applyParameterCapabilityTemplate(
      {},
      template,
      template.model,
      false
    )
    expect(config.rules?.[0].parameters).toEqual({
      image_url: { supported: false, participate_in_selection: true },
      audio_url: { transform: 'audio_url_to_base64' },
      temperature: { max: 0.5 },
    })
    const existing = {
      supported: true,
      transform: 'image_to_png' as const,
      participate_in_selection: false,
    }
    const updated = applyParameterCapabilityTemplate(
      {
        rules: [
          {
            selector: { type: 'exact', value: template.model },
            parameters: { image_url: existing },
          },
        ],
      },
      template,
      template.model,
      true
    )
    expect(updated.rules?.[0].parameters.image_url).toEqual({
      ...existing,
      supported: false,
    })
  })

  it('prioritizes the bound plugin, native channel and matching model without hiding compatible alternatives', () => {
    const native = {
      name: 'Native',
      channelTypes: [7],
      templates: [
        {
          name: 'Example',
          model: 'native',
          parameters: { temperature: { min: 0 } },
        },
      ],
    }
    const sources = [native, doubao]
    const models = ['doubao-seedance-2-5-260628']
    expect(
      rankParameterCapabilityTemplates(sources, { models, channelType: 7 })[0]
        .model
    ).toBe('native')
    expect(rankParameterCapabilityTemplates(sources, { models })[0].name).toBe(
      'Seedance 2.5'
    )
    for (const context of [
      { channelType: 54 },
      { channelType: 105, pluginKeys: ['doubao'] },
      { channelType: 60, pluginKeys: ['other', 'doubao'] },
    ]) {
      const items = rankParameterCapabilityTemplates(sources, {
        ...context,
        models: ['native', ...models],
      })
      expect(items).toHaveLength(5)
      expect(items[0].name).toBe('Seedance 2.5')
    }
  })

  it('accepts automatic duration and integer limits while rejecting gaps, fractions and strings', () => {
    const template = templates[0]
    const config = applyParameterCapabilityTemplate(
      {},
      template,
      'sls-alias',
      false
    )
    for (const duration of [-1, 4, 15]) {
      expect(
        evaluateParameterCapabilities(config, 'sls-alias', { duration })
          .compatible
      ).toBe(true)
    }
    for (const duration of [-2, 0, 3, 4.5, 16, '-1']) {
      expect(
        evaluateParameterCapabilities(config, 'sls-alias', { duration })
          .compatible
      ).toBe(false)
    }
    expect(
      evaluateParameterCapabilities(config, 'sls-alias', {}).compatible
    ).toBe(true)
    expect(
      evaluateParameterCapabilities(config, 'unrelated', { duration: 20 })
        .compatible
    ).toBe(true)
  })

  it('uses each model resolution and duration limits', () => {
    const limits: Record<string, [number, string[]]> = {
      'doubao-seedance-2-0-260128': [15, ['480p', '720p', '1080p', '4k']],
      'doubao-seedance-2-0-fast-260128': [15, ['480p', '720p']],
      'doubao-seedance-2-0-mini-260615': [15, ['480p', '720p']],
      'doubao-seedance-2-5-260628': [30, ['480p', '720p', '1080p']],
    }
    expect(templates.map((template) => template.model)).toEqual(
      Object.keys(limits)
    )
    for (const template of templates) {
      const [maxDuration, resolutions] = limits[template.model]
      const config = applyParameterCapabilityTemplate(
        {},
        template,
        template.model,
        false
      )
      expect(
        evaluateParameterCapabilities(config, template.model, {
          duration: maxDuration,
        }).compatible
      ).toBe(true)
      expect(
        evaluateParameterCapabilities(config, template.model, {
          duration: maxDuration + 1,
        }).compatible
      ).toBe(false)
      for (const resolution of ['480p', '720p', '1080p', '4k']) {
        expect(
          evaluateParameterCapabilities(config, template.model, { resolution })
            .compatible
        ).toBe(resolutions.some((value) => value === resolution))
      }
      expect(
        evaluateParameterCapabilities(config, template.model, {
          service_tier: 'flex',
        }).compatible
      ).toBe(false)
    }
  })

  it.each(templates)(
    'rejects frames and enabled draft for $name while accepting omitted parameters and disabled draft',
    (template) => {
      const config = applyParameterCapabilityTemplate(
        {},
        template,
        template.model,
        false
      )
      for (const request of [{ frames: 29 }, { frames: 0 }, { draft: true }]) {
        expect(
          evaluateParameterCapabilities(config, template.model, request)
            .compatible
        ).toBe(false)
      }
      for (const request of [{}, { draft: false }]) {
        expect(
          evaluateParameterCapabilities(config, template.model, request)
            .compatible
        ).toBe(true)
      }
    }
  )

  it('preserves existing effective constraints unless replacement is requested and does not duplicate rules', () => {
    const template = templates[0]
    const source = { defaults: { duration: { min: 5, max: 10 } } }
    const kept = applyParameterCapabilityTemplate(
      source,
      template,
      template.model,
      false
    )
    expect(
      resolveParameterCapabilities(kept, template.model).duration.capability.min
    ).toBe(5)
    const replaced = applyParameterCapabilityTemplate(
      kept,
      template,
      template.model,
      true
    )
    expect(replaced.rules).toHaveLength(1)
    expect(
      evaluateParameterCapabilities(replaced, template.model, { duration: -1 })
        .compatible
    ).toBe(true)
    expect(source).toEqual({ defaults: { duration: { min: 5, max: 10 } } })
  })
})
