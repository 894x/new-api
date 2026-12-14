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
import { CherryStudio } from '@lobehub/icons'
import { Link } from '@tanstack/react-router'
import {
  lazy,
  Suspense,
  useCallback,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
} from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import {
  ArrowRight,
  Check,
  ChevronDown,
  MessageSquare,
  Search,
  Sparkles,
} from '@/components/icons'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useStatus } from '@/hooks/use-status'
import { getLobeIcon } from '@/lib/lobe-icon'
import { getModuleAccessFromStatus } from '@/lib/nav-modules'
import { cn } from '@/lib/utils'

import {
  STUDIO_LANGUAGES,
  STUDIO_MODELS,
  STUDIO_PROTOCOLS,
  buildCodeSnippet,
  buildEndpointPath,
  cycleBackdropEffect,
  getProviderByModelId,
  resolveGatewayBaseOrigin,
  type StudioBackdropEffect,
  type StudioLanguageId,
  type StudioProtocolId,
} from '../lib/studio-workbench'
import { StudioOrbitBackdrop } from './studio-orbit-backdrop'

const StudioModelExplorer = lazy(() => import('./studio-model-explorer'))

interface StudioApiWorkbenchProps {
  isAuthenticated?: boolean
}

export function StudioApiWorkbench(props: StudioApiWorkbenchProps) {
  const { t } = useTranslation()
  const { status, loading, error } = useStatus()
  const pricing = getModuleAccessFromStatus(status, 'pricing')
  const showExplorer =
    status &&
    !loading &&
    !error &&
    pricing.enabled &&
    (!pricing.requireAuth || props.isAuthenticated)
  const promptRef = useRef<HTMLInputElement>(null)

  const [chosenModel, setChosenModel] = useState<string>()
  const selectedModel = chosenModel ?? STUDIO_MODELS[0].id
  const [protocol, setProtocol] = useState<StudioProtocolId>('chat')
  const [language, setLanguage] = useState<StudioLanguageId>('curl')
  const [prompt, setPrompt] = useState('')
  const [modelPopoverOpen, setModelPopoverOpen] = useState(false)
  const [modelQuery, setModelQuery] = useState('')
  const [backdropEffect, setBackdropEffect] =
    useState<StudioBackdropEffect>('orbit')
  const [pulseKey, setPulseKey] = useState(0)

  const serverAddress =
    typeof status?.server_address === 'string'
      ? status.server_address
      : undefined
  const docsUrl =
    (status?.docs_link as string | undefined) || 'https://docs.newapi.pro'
  const baseOrigin = useMemo(
    () => resolveGatewayBaseOrigin(serverAddress),
    [serverAddress]
  )
  const endpointSuffix = useMemo(
    () => buildEndpointPath(protocol, selectedModel),
    [protocol, selectedModel]
  )
  const fullEndpoint = `${baseOrigin}${endpointSuffix}`
  const activeProvider = useMemo(
    () => getProviderByModelId(selectedModel),
    [selectedModel]
  )
  const effectivePrompt =
    prompt.trim() || t('Hello! Introduce yourself in one line.')
  const codeSnippet = useMemo(
    () =>
      buildCodeSnippet({
        origin: baseOrigin,
        protocol,
        language,
        modelId: selectedModel,
        prompt: effectivePrompt,
      }),
    [baseOrigin, protocol, language, selectedModel, effectivePrompt]
  )

  const filteredModels = useMemo(() => {
    const q = modelQuery.trim().toLowerCase()
    if (!q) return STUDIO_MODELS
    return STUDIO_MODELS.filter(
      (item) =>
        item.id.toLowerCase().includes(q) || item.tag.toLowerCase().includes(q)
    )
  }, [modelQuery])

  const handleSelectModel = useCallback(
    (modelId: string, protocolId?: StudioProtocolId) => {
      setChosenModel(modelId)
      const provider = getProviderByModelId(modelId)
      setProtocol(protocolId ?? provider.defaultProtocol)
      setModelQuery('')
      setModelPopoverOpen(false)
      setPulseKey((k) => k + 1)
    },
    []
  )

  const previewModel = useCallback(
    (modelId: string, protocolId: StudioProtocolId) => {
      handleSelectModel(modelId, protocolId)
      promptRef.current?.focus({ preventScroll: true })
      promptRef.current?.scrollIntoView({ block: 'center' })
    },
    [handleSelectModel]
  )

  const handleCycleBackdrop = () => {
    setBackdropEffect((prev) => cycleBackdropEffect(prev))
    setPulseKey((k) => k + 1)
  }

  let backdropLabel = t('Ambient: Orbit')
  if (backdropEffect === 'resonance') {
    backdropLabel = t('Ambient: Resonance')
  } else if (backdropEffect === 'stream') {
    backdropLabel = t('Ambient: Stream')
  } else if (backdropEffect === 'none') {
    backdropLabel = t('Ambient: Minimal')
  }

  const isExternalDocs = docsUrl.startsWith('http')

  return (
    <>
      <StudioOrbitBackdrop
        effect={backdropEffect}
        activeProviderId={activeProvider.id}
        autoCycle={chosenModel === undefined}
        pulseKey={pulseKey}
      />

      <section
        className='studio-hero-stage'
        aria-labelledby='studio-home-title'
      >
        <div className='studio-composer-stage'>
          {/* Hero Title */}
          <div className='studio-composer-hero'>
            <h1
              id='studio-home-title'
              className='studio-motion-enter'
              style={{ '--studio-stagger': 0 } as CSSProperties}
            >
              {t('Unified AI Model API Gateway')}
            </h1>
            <p
              className='studio-motion-enter'
              style={{ '--studio-stagger': 1 } as CSSProperties}
            >
              {t(
                'One standard endpoint for 50+ upstream providers. Switch protocols, pick a model, and copy ready-to-run API requests.'
              )}
            </p>
          </div>

          {/* Milled-Glass Borderless Omni-Composer */}
          <div
            className='studio-composer-box studio-motion-enter'
            style={{ '--studio-stagger': 2 } as CSSProperties}
          >
            {/* Seamless Top Prompt Input */}
            <div className='studio-prompt-row'>
              <MessageSquare
                className='size-4 shrink-0 text-[var(--studio-muted-foreground)]'
                aria-hidden='true'
              />
              <label htmlFor='studio-quick-prompt' className='sr-only'>
                {t('Test prompt')}
              </label>
              <input
                ref={promptRef}
                id='studio-quick-prompt'
                type='text'
                value={prompt}
                onChange={(event) => setPrompt(event.target.value)}
                placeholder={t(
                  'Type a sample prompt to preview live API code...'
                )}
                className='studio-prompt-input'
              />
            </div>

            {/* Recessed Tonal Code Preview Tray */}
            <div className='studio-code-tray'>
              <div className='mb-2.5 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                <div className='flex min-w-0 flex-1 items-center justify-between gap-2 font-mono text-[12px] sm:justify-start'>
                  <div className='flex min-w-0 items-center gap-2'>
                    <span
                      className='inline-block size-2 shrink-0 rounded-full'
                      style={{ backgroundColor: activeProvider.hex }}
                      aria-hidden='true'
                    />
                    <div className='min-w-0 truncate'>
                      <span className='font-medium text-[var(--studio-foreground)]/90'>
                        {baseOrigin}
                      </span>
                      <span className='text-[var(--studio-muted-foreground)] opacity-80'>
                        {endpointSuffix}
                      </span>
                    </div>
                  </div>
                  <CopyButton
                    value={fullEndpoint}
                    variant='ghost'
                    size='icon'
                    className='size-6 shrink-0 rounded-full text-[var(--studio-muted-foreground)] hover:bg-[var(--studio-surface-hover)] hover:text-[var(--studio-foreground)]'
                    iconClassName='size-3'
                    tooltip={t('Copy endpoint URL')}
                    successTooltip={t('Endpoint copied')}
                    aria-label={t('Copy endpoint URL')}
                  />
                </div>
                <div className='flex shrink-0 items-center justify-between gap-1.5 sm:justify-end'>
                  <div
                    className='studio-mod-capsule'
                    role='group'
                    aria-label={t('Code language')}
                  >
                    {STUDIO_LANGUAGES.map((lang) => {
                      const isActive = language === lang.id
                      return (
                        <button
                          key={lang.id}
                          type='button'
                          aria-pressed={isActive}
                          onClick={() => setLanguage(lang.id)}
                          className='studio-mod-toggle !h-6 !px-2.5 !text-[11.5px]'
                        >
                          {lang.label}
                        </button>
                      )
                    })}
                  </div>
                  <CopyButton
                    value={codeSnippet}
                    variant='ghost'
                    size='sm'
                    className='h-6 rounded-full px-2 text-[11.5px] text-[var(--studio-text-secondary)] hover:bg-[var(--studio-surface-hover)] hover:text-[var(--studio-foreground)]'
                    iconClassName='size-3'
                    tooltip={t('Copy code snippet')}
                    successTooltip={t('Copied!')}
                    aria-label={t('Copy code snippet')}
                  >
                    <span>{t('Copy')}</span>
                  </CopyButton>
                </div>
              </div>
              <pre className='no-scrollbar max-h-[176px] overflow-x-auto overflow-y-auto font-mono text-[11.5px] leading-[1.6] text-[var(--studio-foreground)]/90 sm:max-h-[168px] sm:text-[12.5px]'>
                <code>{codeSnippet}</code>
              </pre>
            </div>

            {/* Single-Row Bottom Toolbar — Far-Right Primary CTA */}
            <div className='studio-composer-toolbar'>
              <div className='studio-toolbar-left'>
                <div
                  className='studio-mod-capsule'
                  role='group'
                  aria-label={t('API protocol')}
                >
                  {STUDIO_PROTOCOLS.map((item) => {
                    const isActive = protocol === item.id
                    return (
                      <button
                        key={item.id}
                        type='button'
                        aria-pressed={isActive}
                        onClick={() => setProtocol(item.id)}
                        className='studio-mod-toggle'
                      >
                        {item.label}
                      </button>
                    )
                  })}
                </div>

                <Tooltip>
                  <TooltipTrigger
                    render={
                      <button
                        type='button'
                        onClick={handleCycleBackdrop}
                        aria-label={backdropLabel}
                        className='studio-toolbar-icon-btn'
                      >
                        <Sparkles className='size-4' aria-hidden='true' />
                      </button>
                    }
                  />
                  <TooltipContent>{backdropLabel}</TooltipContent>
                </Tooltip>
              </div>

              <div className='studio-toolbar-right'>
                {/* Model Picker Popover */}
                <Popover
                  open={modelPopoverOpen}
                  onOpenChange={setModelPopoverOpen}
                >
                  <PopoverTrigger
                    render={
                      <button
                        type='button'
                        className='studio-picker-trigger'
                        aria-label={t('Select model')}
                      >
                        <span className='inline-flex size-4 shrink-0 items-center justify-center'>
                          {getLobeIcon(activeProvider.iconKey, 16)}
                        </span>
                        <span className='truncate font-mono text-[12.5px]'>
                          {selectedModel}
                        </span>
                        <ChevronDown
                          className='size-3.5 shrink-0 text-[var(--studio-muted-foreground)]'
                          aria-hidden='true'
                        />
                      </button>
                    }
                  />
                  <PopoverContent
                    align='end'
                    sideOffset={8}
                    className='studio-popover max-h-(--available-height) w-[276px] overflow-hidden p-2'
                  >
                    <div className='relative mb-2 shrink-0'>
                      <Search
                        className='pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-[var(--studio-muted-foreground)]'
                        aria-hidden='true'
                      />
                      <Input
                        value={modelQuery}
                        onChange={(event) => setModelQuery(event.target.value)}
                        placeholder={t('Search models...')}
                        aria-label={t('Search models...')}
                        className='h-8 rounded-lg border-0 bg-[var(--studio-surface-control)] pl-8 font-mono text-xs shadow-none focus-visible:ring-0'
                      />
                    </div>
                    <ScrollArea className='max-h-[248px] min-h-0'>
                      <div className='flex flex-col gap-0.5 pr-1'>
                        {filteredModels.map((item) => {
                          const prov = getProviderByModelId(item.id)
                          const isSelected = item.id === selectedModel
                          return (
                            <button
                              key={item.id}
                              type='button'
                              data-selected={isSelected || undefined}
                              onClick={() => handleSelectModel(item.id)}
                              className='studio-model-option'
                            >
                              <span className='inline-flex size-4 shrink-0 items-center justify-center'>
                                {getLobeIcon(prov.iconKey, 15)}
                              </span>
                              <span className='min-w-0 flex-1 truncate font-mono'>
                                {item.id}
                              </span>
                              <span className='text-[11px] text-[var(--studio-muted-foreground)]'>
                                {item.tag}
                              </span>
                              {isSelected && (
                                <Check
                                  className='size-3.5 shrink-0 text-[var(--studio-signal)]'
                                  aria-hidden='true'
                                />
                              )}
                            </button>
                          )
                        })}
                        {filteredModels.length === 0 && (
                          <div className='py-6 text-center text-xs text-[var(--studio-muted-foreground)]'>
                            {t('No matching models')}
                          </div>
                        )}
                      </div>
                    </ScrollArea>
                  </PopoverContent>
                </Popover>

                {/* Primary Monochrome Pill CTA */}
                <Link
                  to={props.isAuthenticated ? '/dashboard' : '/sign-up'}
                  className='studio-primary-cta'
                >
                  <span>
                    {props.isAuthenticated
                      ? t('Go to Dashboard')
                      : t('Get Started')}
                  </span>
                  <ArrowRight className='size-3.5' aria-hidden='true' />
                </Link>
              </div>
            </div>
          </div>

          {/* Under-Composer Whisper Meta Bar */}
          <div
            className='studio-composer-under studio-motion-enter'
            style={{ '--studio-stagger': 3 } as CSSProperties}
          >
            <div className='studio-composer-stats'>
              <span>
                <strong>50+</strong> {t('upstream services integrated')}
              </span>
              <span>
                <strong>100+</strong> {t('model billing support')}
              </span>
              <span>
                <strong>50+</strong> {t('compatible API routes')}
              </span>
            </div>

            <div className='flex items-center gap-3'>
              <Link
                to='/pricing'
                className='text-[var(--studio-text-secondary)] transition-colors hover:text-[var(--studio-signal)]'
              >
                {t('View Pricing')}
              </Link>
              <span aria-hidden='true'>·</span>
              {isExternalDocs ? (
                <a
                  href={docsUrl}
                  target='_blank'
                  rel='noopener noreferrer'
                  className='text-[var(--studio-text-secondary)] transition-colors hover:text-[var(--studio-signal)]'
                >
                  {t('Docs')}
                </a>
              ) : (
                <Link
                  to={docsUrl}
                  className='text-[var(--studio-text-secondary)] transition-colors hover:text-[var(--studio-signal)]'
                >
                  {t('Docs')}
                </Link>
              )}
              {props.isAuthenticated && (
                <>
                  <span aria-hidden='true'>·</span>
                  <Link
                    to='/playground'
                    className='text-[var(--studio-text-secondary)] transition-colors hover:text-[var(--studio-signal)]'
                  >
                    {t('Playground')}
                  </Link>
                </>
              )}
            </div>
          </div>

          {/* Compatible Apps Whisper Row */}
          <div
            className='studio-motion-enter mt-6 flex flex-wrap items-center justify-center gap-2'
            style={{ '--studio-stagger': 4 } as CSSProperties}
          >
            <span className='mr-1 text-[11.5px] text-[var(--studio-muted-foreground)]'>
              {t('Works seamlessly with')}
            </span>
            <a
              href='https://cherry-ai.com'
              target='_blank'
              rel='noopener noreferrer'
              className='studio-ecosystem-pill'
            >
              <CherryStudio.Color size={16} className='shrink-0' />
              <span>Cherry Studio</span>
            </a>
            <a
              href='https://ccswitch.io'
              target='_blank'
              rel='noopener noreferrer'
              className='studio-ecosystem-pill'
            >
              <span
                className={cn(
                  'inline-flex size-4 shrink-0 items-center justify-center rounded text-[9px] font-bold',
                  'bg-[var(--studio-surface-active)] text-[var(--studio-signal)]'
                )}
              >
                CC
              </span>
              <span>CC Switch</span>
            </a>
            <Link to='/pricing' className='studio-ecosystem-pill'>
              <span>{t('OpenAI / Claude / Gemini SDKs')}</span>
            </Link>
          </div>
        </div>
      </section>
      {showExplorer && (
        <Suspense fallback={null}>
          <StudioModelExplorer onPreview={previewModel} />
        </Suspense>
      )}
    </>
  )
}
