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
import { Link } from '@tanstack/react-router'
import { useState, type Ref } from 'react'
import { useTranslation } from 'react-i18next'

import { CodeBlockFrame } from '@/components/ai-elements/code-block'
import { CopyButton } from '@/components/copy-button'
import { FileCode2 } from '@/components/icons'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useStatus } from '@/hooks/use-status'

import {
  gatewayOrigin,
  getAgentConfig,
  switchTargets,
  type Agent,
} from '../agents'
import { AgentIcon } from './agent-icon'
import { ProviderSetup } from './provider-setup'

function Snippet(props: { code: string; filename?: string }) {
  const { t } = useTranslation()

  return (
    <CodeBlockFrame
      className='my-2 border-none bg-[#171e2b] text-slate-100 shadow-none dark:bg-black/35 [&>div:first-child]:border-0 [&>div:first-child:not(.relative)]:bg-white/5'
      showToolbar={!!props.filename}
      bodyClassName={props.filename ? undefined : 'mr-11'}
      title={
        <span className='flex items-center gap-2 font-mono text-xs tracking-normal text-slate-200 normal-case'>
          <FileCode2 aria-hidden className='size-4' />
          <span className='truncate'>{props.filename}</span>
          {props.filename && (
            <CopyButton
              className='size-6 hover:bg-white/10 hover:text-white'
              iconClassName='size-3.5'
              value={props.filename}
              tooltip={t('Copy file path')}
            />
          )}
        </span>
      }
      endActions={
        <CopyButton
          value={props.code}
          aria-label={t('Copy code')}
          className='size-7 text-slate-300 hover:bg-white/10 hover:text-white'
        />
      }
      bodyOverlay={
        !props.filename && (
          <CopyButton
            value={props.code}
            aria-label={t('Copy code')}
            className='absolute top-2 right-2 size-7 bg-[#171e2b] text-slate-300 hover:bg-slate-700 hover:text-white'
          />
        )
      }
    >
      <pre className='w-fit min-w-full py-3 pr-4 pl-4 font-mono text-[13px] leading-[1.65]'>
        <code>{props.code}</code>
      </pre>
    </CodeBlockFrame>
  )
}

export function AgentGuide(props: { agent: Agent; ref: Ref<HTMLElement> }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const [shell, setShell] = useState('bash')
  const agent = props.agent
  const [client, setClient] = useState<string>(switchTargets[0].name)
  const target =
    agent.id === 'cc-switch'
      ? (switchTargets.find((item) => item.name === client) ?? switchTargets[0])
      : agent
  const base =
    gatewayOrigin(
      typeof status?.server_address === 'string'
        ? status.server_address
        : undefined
    ) + target.suffix
  const fullUrl = target.suffix === target.endpoint
  const config = getAgentConfig(agent, base, shell === 'powershell')
  const isSwitch = agent.id === 'cc-switch'
  return (
    <article
      ref={props.ref}
      tabIndex={0}
      aria-label={agent.name}
      className='focus-visible:ring-ring/50 [&_p]:text-muted-foreground min-h-0 min-w-0 flex-1 overflow-auto overscroll-contain px-4 pt-4 pb-24 text-sm leading-relaxed outline-none focus-visible:ring-2 focus-visible:ring-inset sm:px-8 [&_h2]:mt-5 [&_h2]:mb-2 [&_h2]:scroll-mt-6 [&_h2]:text-lg [&_h2]:font-semibold'
    >
      <h1 className='mb-2 flex items-center gap-3 text-[28px] leading-tight font-semibold tracking-tight'>
        <AgentIcon id={agent.id} size={36} />
        {agent.name}
      </h1>
      {isSwitch && (
        <Tabs value={client} onValueChange={setClient} className='my-3'>
          <TabsList aria-label={t('Client')} className='max-w-full'>
            {switchTargets.map((item) => (
              <TabsTrigger
                key={item.name}
                value={item.name}
                className='px-2 text-xs sm:text-sm'
              >
                {item.name}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      )}
      <p>
        {t(
          'Install {{tool}} first, then create a gateway API key and choose a model that supports {{protocol}} and tool calls.',
          { tool: agent.name, protocol: target.protocol }
        )}
      </p>
      <div className='mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg bg-[var(--studio-code-tray)] px-3 py-2 text-[13px]'>
        <span className='text-muted-foreground'>
          {fullUrl ? t('Endpoint') : t('Base URL')}
        </span>
        <div className='flex min-w-0 items-center gap-1'>
          <code className='break-all'>{base}</code>
          <CopyButton
            value={base}
            tooltip={fullUrl ? t('Copy full URL') : t('Copy base URL')}
            className='size-6'
            iconClassName='size-3.5'
          />
        </div>
        <div className='flex gap-3 font-medium text-[var(--studio-signal)] sm:ml-auto'>
          <Link to='/keys' className='hover:underline'>
            {t('API Keys')}
          </Link>
          <Link to='/pricing' className='hover:underline'>
            {t('Model Square')}
          </Link>
        </div>
      </div>
      {'key' in agent && (
        <>
          <h2>{t('Set the API key')}</h2>
          <p>
            {t(
              'Run this in your terminal and paste the key at the hidden prompt. Keep this session open for the next steps.'
            )}
          </p>
          <Tabs className='mt-3 gap-0' value={shell} onValueChange={setShell}>
            <TabsList
              aria-label={t('Environment variables')}
              className='group-data-horizontal/tabs:h-8'
            >
              <TabsTrigger value='bash' className='text-xs'>
                Bash
              </TabsTrigger>
              <TabsTrigger value='powershell' className='text-xs'>
                PowerShell 7.1+
              </TabsTrigger>
            </TabsList>
            <TabsContent value='bash'>
              <Snippet
                code={`read -rsp 'API key: ' ${agent.key} && export ${agent.key}; echo`}
              />
            </TabsContent>
            <TabsContent value='powershell'>
              <Snippet
                code={`$env:${agent.key} = Read-Host 'API key' -MaskInput`}
              />
            </TabsContent>
          </Tabs>
        </>
      )}
      {'env' in agent && (
        <>
          <h2>{t('Set the API key')}</h2>
          <p>
            {t(
              'Replace YOUR_KEY in this private user file. Keep it out of your project and version control.'
            )}
          </p>
          <Snippet filename={agent.env} code='NEW_API_KEY=YOUR_KEY' />
        </>
      )}
      {config ? (
        <>
          <h2>{t('Configure the model')}</h2>
          {'file' in agent && (
            <p>
              {t(
                'Merge these settings into the file below. Replace MODEL_ID with the exact model name from the gateway.'
              )}
            </p>
          )}
          {(agent.id === 'kimi-code' || agent.id === 'codebuddy') && (
            <p>
              {t(
                'Replace YOUR_KEY in this private user file. Keep it out of your project and version control.'
              )}
            </p>
          )}
          {agent.id === 'kimi-code' && (
            <p>
              {t(
                'Use the new Kimi Code CLI. Set max_context_size to your model’s context window in tokens.'
              )}
            </p>
          )}
          {agent.suffix === '' && (
            <p>
              {t(
                'Run these commands in the same terminal. Replace MODEL_ID with the exact model name and omit /v1 from the base URL.'
              )}
            </p>
          )}
          {agent.id === 'aider' && (
            <p>
              {t(
                'Set the base URL, then keep the openai/ prefix when replacing MODEL_ID in the launch command.'
              )}
            </p>
          )}
          <Snippet
            filename={'file' in agent ? agent.file : undefined}
            code={config}
          />
        </>
      ) : (
        <ProviderSetup agent={agent} client={client} />
      )}
      <h2>{t('Verify the connection')}</h2>
      {(agent.id === 'qwen-code' || agent.id === 'codebuddy-code') && (
        <p>{t('After starting the CLI, run /model and select New API.')}</p>
      )}
      {agent.id === 'codebuddy' && (
        <p>{t('Reload the IDE and select New API in the model picker.')}</p>
      )}
      {agent.id === 'gemini' && (
        <p>{t('When asked how to sign in, select Gemini API Key.')}</p>
      )}
      {agent.id === 'openclaw' && (
        <p>
          {t(
            'Check that the default model is newapi/MODEL_ID, then open a new chat in the gateway.'
          )}
        </p>
      )}
      {agent.id === 'continue' && (
        <p>{t('Reload the extension and select New API in Agent mode.')}</p>
      )}
      {'command' in agent && <Snippet code={agent.command} />}
      <p>
        {t(
          'Start the client, ask it to reply with OK, then check the model and request status in the usage logs.'
        )}{' '}
        <Link
          to='/usage-logs'
          className='font-medium text-[var(--studio-signal)] hover:underline'
        >
          {t('Usage Logs')}
        </Link>
      </p>
      <h2>{t('Troubleshooting')}</h2>
      <p>
        {t(
          'For 401, check the API key. For 404, check the model name and confirm the gateway supports {{endpoint}}.',
          { endpoint: target.endpoint }
        )}
      </p>
    </article>
  )
}
