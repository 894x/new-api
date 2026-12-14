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
import { useLayoutEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { ErrorState } from '@/components/error-state'
import { ChevronRight, ExternalLink } from '@/components/icons'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { useTheme } from '@/context/theme-provider'
import { useMediaQuery } from '@/hooks/use-media-query'
import { installOverlayScrollbars } from '@/lib/overlay-scrollbars'

import type { Agent } from '../agents'
import type { ModelDocument } from '../types'
import { AgentGuide } from './agent-guide'
import { DocumentCopyActions } from './document-copy-actions'
import { DocumentOutline } from './document-outline'

import frameStyles from '@/styles/model-doc-frame.css?raw'

type ViewerProps = {
  menu: ReactNode
  agent?: Agent
  document?: ModelDocument
  variants: ModelDocument[]
  onModeChange: (slug: string) => void
}

export function ModelDocViewer(props: ViewerProps) {
  const { t } = useTranslation()
  const { resolvedTheme } = useTheme()
  const wide = useMediaQuery('(min-width: 1200px)')
  const [root, setRoot] = useState<Document | HTMLElement | null>(null)
  const [failed, setFailed] = useState(false)

  const doc = props.document
  const agent = props.agent

  useLayoutEffect(() => {
    if (!root || !('documentElement' in root)) return
    const html = root.documentElement
    const styles = getComputedStyle(document.documentElement)
    for (const property of [
      '--foreground',
      '--card',
      '--muted',
      '--muted-foreground',
      '--border',
      '--primary',
      '--primary-foreground',
      '--card-foreground',
      '--studio-signal',
    ]) {
      html.style.setProperty(property, styles.getPropertyValue(property))
    }
    html.style.setProperty('--background', 'transparent')
    html.style.setProperty(
      '--doc-control',
      styles.getPropertyValue('--studio-surface-control')
    )
    html.dataset.theme = resolvedTheme
  }, [resolvedTheme, root])

  useLayoutEffect(() => {
    if (root && 'documentElement' in root) {
      const style = root.createElement('style')
      style.textContent = frameStyles
      root.head.append(style)
      const dispose = installOverlayScrollbars('auto', root)
      return () => {
        dispose()
        style.remove()
      }
    }
  }, [root])

  const labels = {
    agents: t('Agent setup'),
    managers: t('Configuration managers'),
    editors: t('Editor assistants'),
  }
  const outline = root && (
    <DocumentOutline root={root} compact={!wide} updated={doc?.updated_at} />
  )
  return (
    <section
      className='flex min-w-0 flex-1 flex-col'
      aria-label={agent?.name ?? doc?.title}
    >
      <header className='flex h-12 shrink-0 items-center gap-2 px-2 text-[13px] sm:px-8'>
        {props.menu}
        <div className='text-muted-foreground hidden min-w-0 items-center gap-2 sm:flex'>
          <span className='truncate'>
            {agent ? labels[agent.group] : doc?.vendor}
          </span>
          <ChevronRight aria-hidden className='size-3.5 shrink-0' />
        </div>
        <div className='mr-auto flex min-w-0 items-center gap-1.5'>
          {agent && <span className='truncate font-medium'>{agent.name}</span>}
          {doc && (
            <>
              <code className='truncate text-xs' title={doc.model}>
                {doc.model}
              </code>
              <CopyButton
                className='text-muted-foreground size-6'
                iconClassName='size-3.5'
                value={doc.model}
                tooltip={t('Copy model name')}
              />
            </>
          )}
        </div>
        {agent && (
          <a
            href={agent.docs}
            target='_blank'
            rel='noreferrer'
            aria-label={t('Official documentation')}
            className='text-muted-foreground hover:text-foreground flex shrink-0 items-center gap-1.5 text-xs'
          >
            <span className='hidden sm:inline'>
              {t('Official documentation')}
            </span>
            <ExternalLink className='size-4' aria-hidden />
          </a>
        )}
        {doc && props.variants.length > 1 && (
          <Select
            items={props.variants.map((item) => ({
              value: item.slug,
              label: item.interface_name,
            }))}
            value={doc.slug}
            onValueChange={(value) => value && props.onModeChange(value)}
          >
            <SelectTrigger
              size='sm'
              aria-label={t('Switch API mode')}
              className='bg-muted max-w-[40%] shrink-0 border-0 text-xs'
            >
              <SelectValue className='min-w-0 truncate' />
            </SelectTrigger>
            <SelectContent align='end' alignItemWithTrigger={false}>
              <SelectGroup>
                {props.variants.map((item) => (
                  <SelectItem key={item.slug} value={item.slug}>
                    {item.interface_name}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        )}
        {doc && props.variants.length === 1 && (
          <span className='text-muted-foreground hidden max-w-[35%] truncate text-xs sm:block'>
            {doc.interface_name}
          </span>
        )}
        {!wide && outline}
      </header>
      <div className='flex min-h-0 flex-1'>
        {agent && <AgentGuide agent={agent} ref={setRoot} />}
        {doc && failed && (
          <div className='flex-1 overflow-auto'>
            <ErrorState
              className='[&_button]:border-0'
              title={t('Failed to load model document')}
              onRetry={() => setFailed(false)}
            />
          </div>
        )}
        {doc && !failed && (
          <div className='relative min-w-0 flex-1'>
            {!root && (
              <div
                className='absolute inset-0 space-y-5 p-7'
                role='status'
                aria-label={t('Loading...')}
              >
                <Skeleton className='h-8 w-1/2' />
                <Skeleton className='h-4 w-3/4' />
                <Skeleton className='h-60 w-full' />
              </div>
            )}
            <iframe
              className='block size-full border-0 bg-transparent [color-scheme:normal] aria-busy:invisible'
              aria-busy={!root}
              sandbox='allow-same-origin'
              src={`/api/model-docs/${encodeURIComponent(doc.slug)}`}
              title={`${doc.title} - ${doc.interface_name}`}
              onLoad={(event) => {
                const frame = event.currentTarget.contentDocument
                if (
                  !frame ||
                  frame.contentType !== 'text/html' ||
                  !frame.body
                ) {
                  setFailed(true)
                  setRoot(null)
                  return
                }
                const id = frame.querySelector<HTMLElement>('main > .id')
                if (id?.textContent?.trim() === doc.model) id.hidden = true
                setRoot(frame)
              }}
            />
            {root && 'documentElement' in root && (
              <DocumentCopyActions frame={root} />
            )}
          </div>
        )}
        {wide && outline}
      </div>
    </section>
  )
}
