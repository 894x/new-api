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
import type { TFunction } from 'i18next'

import { resolveGatewayBaseOrigin } from '@/features/home/lib/studio-workbench'

const chat = {
  protocol: 'OpenAI Chat Completions',
  endpoint: '/v1/chat/completions',
  suffix: '/v1',
}
const chatEndpoint = { ...chat, suffix: chat.endpoint }
const responses = {
  protocol: 'OpenAI Responses',
  endpoint: '/v1/responses',
  suffix: '/v1',
}
const messages = {
  protocol: 'Anthropic Messages',
  endpoint: '/v1/messages',
  suffix: '',
}
const gemini = {
  protocol: 'Gemini GenerateContent',
  endpoint: '/v1beta/models',
  suffix: '',
}

export const switchTargets = [
  { name: 'Claude Code', ...messages },
  { name: 'Codex CLI', ...responses },
  { name: 'Gemini CLI', ...gemini },
] as const

const traePath = (t: TFunction) =>
  t('Settings → Models → Add model → Custom model')

export const agents = [
  {
    id: 'codex',
    name: 'Codex CLI',
    group: 'cli',
    ...responses,
    command: 'codex',
    key: 'NEW_API_KEY',
    file: '~/.codex/config.toml',
    docs: 'https://developers.openai.com/codex/config-reference/',
  },
  {
    id: 'claude-code',
    name: 'Claude Code',
    group: 'cli',
    ...messages,
    command: 'claude',
    key: 'ANTHROPIC_AUTH_TOKEN',
    docs: 'https://code.claude.com/docs/en/llm-gateway',
  },
  {
    id: 'gemini',
    name: 'Gemini CLI',
    group: 'cli',
    ...gemini,
    command: 'gemini',
    key: 'GEMINI_API_KEY',
    docs: 'https://geminicli.com/docs/reference/configuration/',
  },
  {
    id: 'opencode',
    name: 'OpenCode',
    group: 'cli',
    ...chat,
    command: 'opencode',
    key: 'NEW_API_KEY',
    file: '~/.config/opencode/opencode.json',
    docs: 'https://opencode.ai/docs/providers/',
  },
  {
    id: 'aider',
    name: 'Aider',
    group: 'cli',
    ...chat,
    command: 'aider --model openai/MODEL_ID',
    key: 'OPENAI_API_KEY',
    docs: 'https://aider.chat/docs/llms/openai.html',
  },
  {
    id: 'qwen-code',
    name: 'Qwen Code',
    group: 'cli',
    ...chat,
    command: 'qwen',
    key: 'NEW_API_KEY',
    file: '~/.qwen/settings.json',
    docs: 'https://qwenlm.github.io/qwen-code-docs/en/users/configuration/model-providers/',
  },
  {
    id: 'kimi-code',
    name: 'Kimi Code CLI',
    group: 'cli',
    ...chat,
    command: 'kimi -m newapi',
    file: '~/.kimi-code/config.toml',
    docs: 'https://moonshotai.github.io/kimi-code/zh/configuration/providers.html',
  },
  {
    id: 'codebuddy-code',
    name: 'CodeBuddy Code',
    group: 'cli',
    ...chatEndpoint,
    command: 'codebuddy',
    key: 'NEW_API_KEY',
    file: '~/.codebuddy/models.json',
    docs: 'https://www.codebuddy.cn/docs/cli/models',
  },
  {
    id: 'cursor',
    name: 'Cursor',
    group: 'editors',
    ...chat,
    path: () =>
      'Cursor Settings → Models → API Keys → OpenAI API Key → Override OpenAI Base URL',
    docs: 'https://forum.cursor.com/t/how-to-use-a-custom-openai-compatible-api-in-cursor-setup-limits-and-tips/171497',
  },
  {
    id: 'trae',
    name: 'TRAE',
    group: 'editors',
    ...chatEndpoint,
    path: traePath,
    docs: 'https://docs.trae.cn/ide_custom-models?lang=zh',
  },
  {
    id: 'codebuddy',
    name: 'CodeBuddy',
    group: 'editors',
    ...chatEndpoint,
    file: '~/.codebuddy/models.json',
    docs: 'https://www.codebuddy.cn/docs/ide/Features/models',
  },
  {
    id: 'qoder-cn',
    name: 'Qoder CN',
    group: 'editors',
    ...chat,
    path: (t: TFunction) =>
      t('Settings → Models → Add model → Custom → OpenAI Compatible'),
    docs: 'https://docs.qoder.cn/qoder/custom-models',
  },
  {
    id: 'zcode',
    name: 'ZCode',
    group: 'editors',
    ...chat,
    path: (t: TFunction) =>
      t('Settings → Model settings → Add provider → Custom provider'),
    docs: 'https://zcode.z.ai/cn/docs/configuration',
  },
  {
    id: 'cline',
    name: 'Cline',
    group: 'editors',
    ...chat,
    path: () => 'Cline → Settings → API Provider → OpenAI Compatible',
    docs: 'https://github.com/cline/cline/blob/main/docs/provider-config/openai-compatible.mdx',
  },
  {
    id: 'kilo',
    name: 'Kilo Code',
    group: 'editors',
    ...chat,
    path: () =>
      'Kilo Code → Settings → AI Providers → Add AI Provider → OpenAI Compatible',
    docs: 'https://kilo.ai/docs/ai-providers/openai-compatible',
  },
  {
    id: 'vscode',
    name: 'VS Code · GitHub Copilot',
    group: 'editors',
    ...chatEndpoint,
    path: () =>
      'Chat: Manage Language Models → Add Models → Custom Endpoint → Chat Completions',
    docs: 'https://code.visualstudio.com/docs/agent-customization/model-providers',
  },
  {
    id: 'continue',
    name: 'Continue',
    group: 'editors',
    ...chat,
    file: '~/.continue/config.yaml',
    env: '~/.continue/.env',
    docs: 'https://docs.continue.dev/reference',
  },
  {
    id: 'openclaw',
    name: 'OpenClaw',
    group: 'agents',
    ...chat,
    command: 'openclaw models status',
    file: '~/.openclaw/openclaw.json',
    env: '~/.openclaw/.env',
    docs: 'https://docs.openclaw.ai/gateway/config-tools/custom-providers',
  },
  {
    id: 'hermes',
    name: 'Hermes Agent',
    group: 'agents',
    ...chat,
    path: () => 'hermes model → Custom endpoint',
    docs: 'https://github.com/NousResearch/hermes-agent/blob/main/website/docs/integrations/providers.md',
  },
  {
    id: 'workbuddy',
    name: 'WorkBuddy',
    group: 'agents',
    ...chatEndpoint,
    path: (t: TFunction) => t('Settings → Models → Add model → Custom API'),
    docs: 'https://www.codebuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/Model',
  },
  {
    id: 'trae-work',
    name: 'TraeWork',
    group: 'agents',
    ...chatEndpoint,
    path: traePath,
    docs: 'https://docs.trae.cn/work_models',
  },
  {
    id: 'qwenpaw',
    name: 'QwenPaw',
    group: 'agents',
    ...chat,
    path: (t: TFunction) => t('Settings → Models → Add provider'),
    docs: 'https://github.com/agentscope-ai/QwenPaw/blob/main/website/public/docs/models.en.md',
  },
  {
    id: 'cc-switch',
    name: 'CC Switch',
    group: 'managers',
    ...messages,
    docs: 'https://github.com/farion1231/cc-switch/blob/main/docs/user-manual/zh/2-providers/2.1-add.md',
  },
  {
    id: 'ccr',
    name: 'Claude Code Router',
    group: 'managers',
    ...chat,
    path: () =>
      'ccr ui → Providers → Add Provider → Other / custom API endpoint',
    docs: 'https://github.com/musistudio/claude-code-router/blob/main/docs/src/content/docs/en/guides.md',
  },
] as const

export type Agent = (typeof agents)[number]

export function getAgentGroupLabels(
  t: TFunction
): Record<Agent['group'], string> {
  return {
    cli: t('Coding CLIs'),
    editors: t('IDEs and editors'),
    agents: t('General-purpose agents'),
    managers: t('Configuration managers'),
  }
}

export function gatewayOrigin(serverAddress?: string) {
  const raw = resolveGatewayBaseOrigin(serverAddress)
  const url = URL.canParse(raw) ? new URL(raw) : new URL(window.location.origin)
  return url.origin + url.pathname.replace(/\/+$/, '').replaceAll("'", '%27')
}

export function getAgentConfig(
  agent: Agent,
  base: string,
  powerShell: boolean
) {
  const env = (key: string, value: string) =>
    powerShell ? `$env:${key} = '${value}'` : `export ${key}='${value}'`
  switch (agent.id) {
    case 'codex':
      return `model = "MODEL_ID"
model_provider = "newapi"

[model_providers.newapi]
name = "New API"
base_url = "${base}"
env_key = "NEW_API_KEY"
wire_api = "responses"`
    case 'claude-code':
      return [
        env('ANTHROPIC_BASE_URL', base),
        env('ANTHROPIC_MODEL', 'MODEL_ID'),
      ].join('\n')
    case 'gemini':
      return [
        env('GOOGLE_GEMINI_BASE_URL', base),
        env('GEMINI_MODEL', 'MODEL_ID'),
      ].join('\n')
    case 'aider':
      return env('OPENAI_API_BASE', base)
    case 'qwen-code':
      return `{
  "modelProviders": {
    "openai": [
      {
        "id": "MODEL_ID",
        "name": "New API",
        "baseUrl": "${base}",
        "envKey": "NEW_API_KEY"
      }
    ]
  }
}`
    case 'kimi-code':
      return `[providers.newapi]
type = "openai"
base_url = "${base}"
api_key = "YOUR_KEY"

[models.newapi]
provider = "newapi"
model = "MODEL_ID"
max_context_size = 131072
capabilities = ["tool_use"]`
    case 'codebuddy':
    case 'codebuddy-code':
      return `{
  "models": [
    {
      "id": "MODEL_ID",
      "name": "New API",
      "vendor": "OpenAI",
      "url": "${base}",
      "apiKey": "${agent.id === 'codebuddy' ? 'YOUR_KEY' : '${NEW_API_KEY}'}",
      "supportsToolCall": true
    }
  ]
}`
    case 'openclaw':
      return `{
  "models": {
    "mode": "merge",
    "providers": {
      "newapi": {
        "baseUrl": "${base}",
        "api": "openai-completions",
        "apiKey": "\${NEW_API_KEY}",
        "models": [{ "id": "MODEL_ID", "name": "MODEL_ID" }]
      }
    }
  },
  "agents": { "defaults": { "model": { "primary": "newapi/MODEL_ID" } } }
}`
    case 'continue':
      return `name: New API
version: 1.0.0
schema: v1
models:
  - name: New API
    provider: openai
    model: MODEL_ID
    apiBase: "${base}"
    apiKey: \${{ secrets.NEW_API_KEY }}
    capabilities: [tool_use]`
    case 'opencode':
      return `{
  "$schema": "https://opencode.ai/config.json",
  "model": "newapi/coder",
  "providers": {
    "newapi": {
      "env": ["NEW_API_KEY"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": { "baseURL": "${base}" },
      "models": { "coder": { "modelID": "MODEL_ID" } }
    }
  }
}`
    default:
      return ''
  }
}
