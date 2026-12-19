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
import { useTranslation } from 'react-i18next'

import type { Agent } from '../agents'

export function ProviderSetup(props: { agent: Agent; client: string }) {
  const { t } = useTranslation()
  const agent = props.agent
  if (agent.id === 'cc-switch') {
    return (
      <>
        <h2>{t('Add Provider')}</h2>
        <p>
          {t(
            'In CC Switch, select {{client}}, open Direct mode and add a custom provider. Name it New API.',
            { client: props.client }
          )}
        </p>
        <h2>{t('Configure the model')}</h2>
        <p>
          {t(
            'Paste the address above and your gateway API key into the provider settings. Use the exact model name from the gateway.'
          )}
        </p>
        <div className='mt-2 rounded-lg bg-[var(--studio-code-tray)] px-4 py-3 text-[13px]'>
          {props.client === 'Codex CLI' &&
            t(
              'Select Responses and check that base_url ends in /v1. A Chat Completions upstream needs routing mode.'
            )}
          {props.client === 'Claude Code' &&
            t(
              'Use Anthropic Messages. Check ANTHROPIC_BASE_URL without /v1 and set ANTHROPIC_MODEL to the model ID.'
            )}
          {props.client === 'Gemini CLI' &&
            t(
              'Check GOOGLE_GEMINI_BASE_URL without /v1beta and select API key authentication.'
            )}
        </div>
        <h2>{t('Switch providers')}</h2>
        <p>
          {t(
            'Save and enable New API, then reopen {{client}}. To roll back, enable the previous provider and start a new session.',
            { client: props.client }
          )}
        </p>
      </>
    )
  }
  if (!('path' in agent)) return null
  const traeNote = t(
    'Select OpenAI Chat Completions and turn on Full URL. Save the model and select it in the chat.'
  )
  const notes = {
    trae: traeNote,
    'trae-work': traeNote,
    'qoder-cn': t(
      'Choose Chat Completions API, validate the model ID, then select the saved model in the chat.'
    ),
    zcode: t(
      'Name the provider New API, choose Chat Completions and add the model. Select it in ZCode Agent.'
    ),
    workbuddy: t(
      'In advanced settings, enable Custom protocol to use the full URL as entered. Save and select the custom model.'
    ),
    qwenpaw: t(
      'Set the provider ID to newapi and select OpenAI Chat Completions. Save, add the model under this provider, test its connection and select it as the default chat model.'
    ),
    hermes: t(
      'Run hermes model outside a chat. Finish the wizard, then start a new session with hermes.'
    ),
    ccr: t(
      'Check one model with Check Connection. This sends a real request. In Agent Config, select the saved provider and model for your client.'
    ),
    cursor: t(
      'Verify the key, add the model under Models and try Ask first. Agent mode may also require Responses.'
    ),
    cline: t(
      'Set Model ID and check both Plan and Act if you use separate models.'
    ),
    kilo: t(
      'Pick a model from the list or enter its ID manually if discovery is unavailable.'
    ),
    vscode: t(
      'Give the group a name and use the full endpoint including /chat/completions. Enable tool calling only for a supported model.'
    ),
  }
  return (
    <>
      <h2>{t('Add Provider')}</h2>
      <div className='rounded-lg bg-[var(--studio-code-tray)] px-4 py-3 font-mono text-[13px]'>
        {agent.path(t)}
      </div>
      <h2>{t('Configure the model')}</h2>
      <p>
        {t(
          'Paste the address above and your gateway API key into the provider settings. Use the exact model name from the gateway.'
        )}
      </p>
      <p className='mt-2'>{notes[agent.id]}</p>
    </>
  )
}
