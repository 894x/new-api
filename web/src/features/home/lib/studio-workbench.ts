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
export type StudioProviderId =
  | 'openai'
  | 'claude'
  | 'gemini'
  | 'deepseek'
  | 'qwen'
  | 'zhipu'
  | 'kimi'
  | 'minimax'

export type StudioProtocolId = 'chat' | 'responses' | 'claude' | 'gemini'

export type StudioLanguageId = 'curl' | 'python' | 'javascript'

export type StudioBackdropEffect = 'orbit' | 'resonance' | 'stream' | 'none'

export interface StudioProviderSpec {
  id: StudioProviderId
  label: string
  iconKey: string
  rgb: string
  hex: string
  hex2: string
  defaultProtocol: StudioProtocolId
}

export interface StudioModelOption {
  id: string
  providerId: StudioProviderId
  tag: string
}

export const STUDIO_PROVIDERS: readonly StudioProviderSpec[] = [
  {
    id: 'openai',
    label: 'OpenAI',
    iconKey: 'OpenAI',
    rgb: '16, 185, 129',
    hex: '#10B981',
    hex2: '#34D399',
    defaultProtocol: 'chat',
  },
  {
    id: 'claude',
    label: 'Claude',
    iconKey: 'Claude.Color',
    rgb: '217, 119, 87',
    hex: '#D97757',
    hex2: '#F59E0B',
    defaultProtocol: 'claude',
  },
  {
    id: 'gemini',
    label: 'Gemini',
    iconKey: 'Gemini.Color',
    rgb: '49, 134, 255',
    hex: '#3186FF',
    hex2: '#34D399',
    defaultProtocol: 'gemini',
  },
  {
    id: 'deepseek',
    label: 'DeepSeek',
    iconKey: 'DeepSeek.Color',
    rgb: '77, 107, 254',
    hex: '#4D6BFE',
    hex2: '#818CF8',
    defaultProtocol: 'chat',
  },
  {
    id: 'qwen',
    label: 'Qwen',
    iconKey: 'Qwen.Color',
    rgb: '111, 105, 247',
    hex: '#6F69F7',
    hex2: '#A78BFA',
    defaultProtocol: 'chat',
  },
  {
    id: 'zhipu',
    label: 'GLM',
    iconKey: 'Zhipu.Color',
    rgb: '56, 89, 255',
    hex: '#3859FF',
    hex2: '#60A5FA',
    defaultProtocol: 'chat',
  },
  {
    id: 'kimi',
    label: 'Kimi',
    iconKey: 'Kimi.Color',
    rgb: '23, 131, 255',
    hex: '#1783FF',
    hex2: '#38BDF8',
    defaultProtocol: 'chat',
  },
  {
    id: 'minimax',
    label: 'MiniMax',
    iconKey: 'Minimax.Color',
    rgb: '236, 72, 128',
    hex: '#EC4880',
    hex2: '#FB7185',
    defaultProtocol: 'chat',
  },
]

export const STUDIO_MODELS: readonly StudioModelOption[] = [
  { id: 'gpt-4.1', providerId: 'openai', tag: 'OpenAI' },
  { id: 'gpt-5', providerId: 'openai', tag: 'OpenAI' },
  { id: 'claude-sonnet-4-6', providerId: 'claude', tag: 'Anthropic' },
  { id: 'claude-opus-4-6', providerId: 'claude', tag: 'Anthropic' },
  { id: 'gemini-2.5-pro', providerId: 'gemini', tag: 'Google' },
  { id: 'gemini-2.5-flash', providerId: 'gemini', tag: 'Google' },
  { id: 'deepseek-chat', providerId: 'deepseek', tag: 'DeepSeek' },
  { id: 'deepseek-reasoner', providerId: 'deepseek', tag: 'DeepSeek' },
  { id: 'qwen3-max', providerId: 'qwen', tag: 'Alibaba' },
  { id: 'glm-4.5', providerId: 'zhipu', tag: 'Zhipu' },
  { id: 'kimi-k2', providerId: 'kimi', tag: 'Moonshot' },
  { id: 'MiniMax-M1', providerId: 'minimax', tag: 'MiniMax' },
]

export const STUDIO_PROTOCOLS: readonly {
  id: StudioProtocolId
  label: string
}[] = [
  { id: 'chat', label: 'Chat' },
  { id: 'responses', label: 'Responses' },
  { id: 'claude', label: 'Claude' },
  { id: 'gemini', label: 'Gemini' },
]

export const STUDIO_LANGUAGES: readonly {
  id: StudioLanguageId
  label: string
}[] = [
  { id: 'curl', label: 'cURL' },
  { id: 'python', label: 'Python' },
  { id: 'javascript', label: 'Node.js' },
]

const BACKDROP_EFFECT_ORDER: readonly StudioBackdropEffect[] = [
  'orbit',
  'resonance',
  'stream',
  'none',
]

export function cycleBackdropEffect(
  current: StudioBackdropEffect
): StudioBackdropEffect {
  const index = BACKDROP_EFFECT_ORDER.indexOf(current)
  if (index === -1) return 'orbit'
  return BACKDROP_EFFECT_ORDER[(index + 1) % BACKDROP_EFFECT_ORDER.length]
}

export function getProviderByModelId(modelId: string): StudioProviderSpec {
  const option = STUDIO_MODELS.find((item) => item.id === modelId)
  const provider = STUDIO_PROVIDERS.find(
    (item) => item.id === option?.providerId
  )
  return provider ?? STUDIO_PROVIDERS[0]
}

export function resolveGatewayBaseOrigin(serverAddress?: string): string {
  const raw = (serverAddress || '').trim()
  if (raw && /^https?:\/\//i.test(raw)) {
    return raw.replace(/\/+$/, '').replace(/\/v1(?:beta)?$/i, '')
  }
  if (typeof window !== 'undefined' && window.location?.origin) {
    return window.location.origin.replace(/\/+$/, '')
  }
  return 'https://api.example.com'
}

export function buildEndpointPath(
  protocol: StudioProtocolId,
  modelId: string
): string {
  if (protocol === 'responses') return '/v1/responses'
  if (protocol === 'claude') return '/v1/messages'
  if (protocol === 'gemini') {
    return `/v1beta/models/${modelId}:generateContent`
  }
  return '/v1/chat/completions'
}

function escapeSingleQuotedShell(value: string): string {
  return value.replaceAll("'", "'\"'\"'")
}

function escapeDoubleQuotedString(value: string): string {
  return value
    .replaceAll('\\', '\\\\')
    .replaceAll('"', '\\"')
    .replaceAll('\r', '')
    .replaceAll('\n', '\\n')
}

export function buildCodeSnippet(params: {
  origin: string
  protocol: StudioProtocolId
  language: StudioLanguageId
  modelId: string
  prompt: string
}): string {
  const promptText = params.prompt.trim() || 'Hello!'
  const safeJsonPrompt = escapeDoubleQuotedString(promptText)
  const endpoint = `${params.origin}${buildEndpointPath(params.protocol, params.modelId)}`

  if (params.language === 'curl') {
    if (params.protocol === 'responses') {
      const body = `{"model":"${params.modelId}","input":"${safeJsonPrompt}"}`
      return [
        `curl -X POST "${endpoint}" \\`,
        '  -H "Authorization: Bearer $API_KEY" \\',
        '  -H "Content-Type: application/json" \\',
        `  -d '${escapeSingleQuotedShell(body)}'`,
      ].join('\n')
    }

    if (params.protocol === 'claude') {
      const body = `{"model":"${params.modelId}","max_tokens":1024,"messages":[{"role":"user","content":"${safeJsonPrompt}"}]}`
      return [
        `curl -X POST "${endpoint}" \\`,
        '  -H "x-api-key: $API_KEY" \\',
        '  -H "anthropic-version: 2023-06-01" \\',
        '  -H "Content-Type: application/json" \\',
        `  -d '${escapeSingleQuotedShell(body)}'`,
      ].join('\n')
    }

    if (params.protocol === 'gemini') {
      const body = `{"contents":[{"role":"user","parts":[{"text":"${safeJsonPrompt}"}]}]}`
      return [
        `curl -X POST "${endpoint}" \\`,
        '  -H "x-goog-api-key: $API_KEY" \\',
        '  -H "Content-Type: application/json" \\',
        `  -d '${escapeSingleQuotedShell(body)}'`,
      ].join('\n')
    }

    const body = `{"model":"${params.modelId}","messages":[{"role":"user","content":"${safeJsonPrompt}"}]}`
    return [
      `curl -X POST "${endpoint}" \\`,
      '  -H "Authorization: Bearer $API_KEY" \\',
      '  -H "Content-Type: application/json" \\',
      `  -d '${escapeSingleQuotedShell(body)}'`,
    ].join('\n')
  }

  if (params.language === 'python') {
    if (params.protocol === 'responses') {
      return [
        'from openai import OpenAI',
        '',
        `client = OpenAI(base_url="${params.origin}/v1", api_key="sk-...")`,
        'res = client.responses.create(',
        `    model="${params.modelId}",`,
        `    input="${safeJsonPrompt}",`,
        ')',
        'print(res.output_text)',
      ].join('\n')
    }

    if (params.protocol === 'claude') {
      return [
        'from anthropic import Anthropic',
        '',
        `client = Anthropic(base_url="${params.origin}", api_key="sk-...")`,
        'msg = client.messages.create(',
        `    model="${params.modelId}",`,
        '    max_tokens=1024,',
        `    messages=[{"role": "user", "content": "${safeJsonPrompt}"}],`,
        ')',
        'print(msg.content[0].text)',
      ].join('\n')
    }

    if (params.protocol === 'gemini') {
      return [
        'from google import genai',
        '',
        'client = genai.Client(',
        '    api_key="sk-...",',
        `    http_options={"base_url": "${params.origin}"},`,
        ')',
        'res = client.models.generate_content(',
        `    model="${params.modelId}",`,
        `    contents="${safeJsonPrompt}",`,
        ')',
        'print(res.text)',
      ].join('\n')
    }

    return [
      'from openai import OpenAI',
      '',
      `client = OpenAI(base_url="${params.origin}/v1", api_key="sk-...")`,
      'res = client.chat.completions.create(',
      `    model="${params.modelId}",`,
      `    messages=[{"role": "user", "content": "${safeJsonPrompt}"}],`,
      ')',
      'print(res.choices[0].message.content)',
    ].join('\n')
  }

  // Node.js (JavaScript / TypeScript)
  if (params.protocol === 'responses') {
    return [
      'import OpenAI from "openai";',
      '',
      `const client = new OpenAI({ baseURL: "${params.origin}/v1", apiKey: "sk-..." });`,
      'const res = await client.responses.create({',
      `  model: "${params.modelId}",`,
      `  input: "${safeJsonPrompt}",`,
      '});',
      'console.log(res.output_text);',
    ].join('\n')
  }

  if (params.protocol === 'claude') {
    return [
      'import Anthropic from "@anthropic-ai/sdk";',
      '',
      `const client = new Anthropic({ baseURL: "${params.origin}", apiKey: "sk-..." });`,
      'const msg = await client.messages.create({',
      `  model: "${params.modelId}",`,
      '  max_tokens: 1024,',
      `  messages: [{ role: "user", content: "${safeJsonPrompt}" }],`,
      '});',
      'console.log(msg.content[0]);',
    ].join('\n')
  }

  if (params.protocol === 'gemini') {
    return [
      'import { GoogleGenAI } from "@google/genai";',
      '',
      'const ai = new GoogleGenAI({',
      '  apiKey: "sk-...",',
      `  httpOptions: { baseUrl: "${params.origin}" },`,
      '});',
      'const res = await ai.models.generateContent({',
      `  model: "${params.modelId}",`,
      `  contents: "${safeJsonPrompt}",`,
      '});',
      'console.log(res.text);',
    ].join('\n')
  }

  return [
    'import OpenAI from "openai";',
    '',
    `const client = new OpenAI({ baseURL: "${params.origin}/v1", apiKey: "sk-..." });`,
    'const res = await client.chat.completions.create({',
    `  model: "${params.modelId}",`,
    `  messages: [{ role: "user", content: "${safeJsonPrompt}" }],`,
    '});',
    'console.log(res.choices[0].message.content);',
  ].join('\n')
}
