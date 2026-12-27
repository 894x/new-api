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
import type {
  ParameterCapabilityConfig,
  ParameterCapabilityTemplate,
  ParameterCapabilityTemplateSource,
} from '../types'
import {
  hasMediaCapability,
  resolveParameterCapabilities,
} from './parameter-capabilities'

export type TemplateContext = {
  models: string[]
  channelType?: number
  pluginKeys?: string[]
}

// Keep other providers available for upstream aliases and compatible gateways.
export function rankParameterCapabilityTemplates(
  sources: ParameterCapabilityTemplateSource[],
  context: TemplateContext
) {
  const models = new Set(context.models)
  const keys = new Set(context.pluginKeys)
  return sources
    .flatMap((source) => {
      const bound = source.pluginKey && keys.has(source.pluginKey)
      const channelMatch =
        context.channelType !== undefined &&
        source.channelTypes?.includes(context.channelType)
      let priority = 0
      if (bound) priority = 4
      else if (channelMatch) priority = 2
      return source.templates.map((template) => ({
        ...template,
        id: JSON.stringify([
          source.pluginKey,
          source.channelTypes,
          template.model,
          template.name,
        ]),
        sourceName: source.name,
        pluginKey: source.pluginKey,
        priority: priority + Number(models.has(template.model)),
      }))
    })
    .sort((a, b) => b.priority - a.priority)
}

export function applyParameterCapabilityTemplate(
  config: ParameterCapabilityConfig,
  template: ParameterCapabilityTemplate,
  model: string,
  replace: boolean,
  legacyChannel = true
): ParameterCapabilityConfig {
  const parameters = { ...template.parameters }
  const targetModel = model.trim()
  const effective = resolveParameterCapabilities(config, targetModel)
  const rules = [...(config.rules || [])]
  let index = -1
  for (let candidate = rules.length - 1; candidate >= 0; candidate--) {
    const selector = rules[candidate].selector
    if (selector.type === 'exact' && selector.value === targetModel) {
      index = candidate
      break
    }
  }
  for (const [path, parameter] of Object.entries(parameters)) {
    if (hasMediaCapability(path, parameter)) {
      // Never copy a template's legacy conversion settings into a new rule.
      // An explicit replacement changes only support, retaining local settings.
      if (
        parameter.supported === undefined ||
        (!replace && Object.hasOwn(effective, path))
      ) {
        delete parameters[path]
        continue
      }
      parameters[path] = {
        ...rules[index]?.parameters[path],
        supported: parameter.supported,
        ...(legacyChannel &&
          !Object.hasOwn(effective, path) && {
            participate_in_selection: true,
          }),
      }
    } else if (!replace && Object.hasOwn(effective, path)) {
      parameters[path] = { ...effective[path].capability }
    }
  }
  const rule = {
    name: template.version
      ? `${template.name} (${template.version})`
      : template.name,
    selector: { type: 'exact' as const, value: targetModel },
    parameters: {
      ...(index >= 0 ? rules[index].parameters : {}),
      ...parameters,
    },
  }
  if (index >= 0) {
    rules[index] = { ...rule, name: rules[index].name || rule.name }
  } else {
    rules.push(rule)
  }
  return { ...config, rules }
}
