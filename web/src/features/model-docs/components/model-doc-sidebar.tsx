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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { ChevronRight, FileText, SearchIcon, XIcon } from '@/components/icons'
import { DoodleNavIcon } from '@/components/layout/components/hand-drawn-nav-icons'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { agents } from '../agents'
import type { ModelDocumentGroup } from '../types'
import { AgentIcon } from './agent-icon'

type SidebarProps = {
  groups: ModelDocumentGroup[]
  loading: boolean
  failed: boolean
  onRetry: () => void
  search: string
  vendor: string
  category: string
  selectedGuide?: string
  selectedModel?: string
  onSearchChange: (value: string) => void
  onVendorChange: (value: string) => void
  onCategoryChange: (value: string) => void
  onSelect: () => void
}

function CatalogFilter(props: {
  label: string
  all: string
  values: string[]
  labels?: Record<string, string>
  value: string
  onChange: (value: string) => void
}) {
  const items = [
    { value: '', label: props.all },
    ...props.values.map((value) => ({
      value,
      label: props.labels?.[value] ?? value,
    })),
  ]
  return (
    <Select
      items={items}
      value={props.value}
      onValueChange={(value) => value !== null && props.onChange(value)}
    >
      <SelectTrigger
        size='sm'
        className='w-full min-w-0 border-0 bg-[var(--studio-surface-control)] px-2 text-xs'
        aria-label={props.label}
      >
        <SelectValue className='min-w-0 truncate' />
      </SelectTrigger>
      <SelectContent align='start' alignItemWithTrigger={false}>
        <SelectGroup>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}

function rowClass(selected: boolean) {
  return cn(
    'flex min-h-7 items-center gap-2.5 rounded-md px-2.5 py-1 text-[13px] leading-5 transition-colors focus-visible:outline-ring',
    selected
      ? 'bg-[var(--studio-signal)]/10 font-semibold text-[var(--studio-signal)]'
      : 'text-foreground/80 hover:bg-muted hover:text-foreground'
  )
}

export function ModelDocSidebar(props: SidebarProps) {
  const { t } = useTranslation()
  const categories: Record<string, string> = {
    video: t('Video'),
    image: t('Image'),
    audio: t('Audio'),
    text: t('Text'),
    embedding: t('Embeddings'),
    rerank: t('Rerank'),
  }
  const query = props.search.trim().toLowerCase()
  const sections = [
    { id: 'agents', label: t('Agent setup') },
    { id: 'managers', label: t('Configuration managers') },
    { id: 'editors', label: t('Editor assistants') },
  ]
  const { vendors, kinds } = useMemo(() => {
    const variants = props.groups.flatMap((group) => group.variants)
    return {
      vendors: [...new Set(variants.map((item) => item.vendor))].sort(),
      kinds: [...new Set(variants.map((item) => item.category))].sort(),
    }
  }, [props.groups])
  const matches = props.groups.flatMap((group) => {
    const match = group.variants.find(
      (doc) =>
        (!props.vendor || props.vendor === doc.vendor) &&
        (!props.category || props.category === doc.category) &&
        [
          doc.title,
          doc.model,
          doc.vendor,
          doc.category,
          categories[doc.category],
          doc.summary,
          doc.interface_name,
        ].some((value) => value?.toLowerCase().includes(query))
    )
    return match ? [match] : []
  })
  const byVendor = new Map<string, typeof matches>()
  for (const item of matches) {
    const vendorDocs = byVendor.get(item.vendor)
    if (vendorDocs) vendorDocs.push(item)
    else byVendor.set(item.vendor, [item])
  }
  const filtered = Boolean(props.search || props.vendor || props.category)
  return (
    <nav
      className='flex min-h-0 flex-1 flex-col'
      aria-label={t('Developer docs')}
    >
      <div className='px-4 pb-2'>
        <div className='flex h-12 items-center gap-2 text-sm font-semibold'>
          <DoodleNavIcon href='/model-docs' className='size-5' />
          {t('Developer docs')}
        </div>
        <div className='relative'>
          <SearchIcon
            aria-hidden
            className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2'
          />
          <Input
            value={props.search}
            onChange={(event) => props.onSearchChange(event.target.value)}
            placeholder={t('Search docs')}
            aria-label={t('Search docs')}
            className='rounded-lg border-0 bg-[var(--studio-surface-control)] px-8 md:text-[13px]'
          />
          {props.search && (
            <Button
              variant='ghost'
              size='icon-xs'
              aria-label={t('Clear search')}
              className='absolute top-1 right-1'
              onClick={() => props.onSearchChange('')}
            >
              <XIcon aria-hidden />
            </Button>
          )}
        </div>
      </div>
      <ScrollArea className='min-h-0 flex-1'>
        <div className='space-y-2 px-3 pt-1 pb-6'>
          {sections.map((section) => {
            const tools = agents.filter(
              (agent) =>
                agent.group === section.id &&
                [
                  agent.name,
                  agent.id,
                  agent.protocol,
                  agent.endpoint,
                  section.label,
                  'key' in agent ? agent.key : '',
                  'file' in agent ? agent.file : '',
                  'path' in agent ? agent.path : '',
                ].some((value) => value.toLowerCase().includes(query))
            )
            if (!tools.length) return null
            return (
              <Collapsible
                key={section.id + (query ? '-search' : '')}
                defaultOpen
              >
                <CollapsibleTrigger
                  render={
                    <Button
                      variant='ghost'
                      size='sm'
                      className='group text-muted-foreground w-full justify-between border-0 px-2.5 text-[13px] font-semibold aria-expanded:bg-blue-200/55 aria-expanded:text-blue-950 aria-expanded:hover:bg-blue-200/75 dark:aria-expanded:bg-sky-300/20 dark:aria-expanded:text-sky-50 dark:aria-expanded:hover:bg-sky-300/25'
                    />
                  }
                >
                  {section.label}
                  <ChevronRight
                    aria-hidden
                    className='size-4 transition-transform group-aria-expanded:rotate-90 group-aria-expanded:text-blue-700 dark:group-aria-expanded:text-sky-200'
                  />
                </CollapsibleTrigger>
                <CollapsibleContent className='pt-1'>
                  {tools.map((agent) => (
                    <Link
                      key={agent.id}
                      to='/model-docs'
                      search={{ guide: agent.id }}
                      onClick={props.onSelect}
                      aria-current={
                        agent.id === props.selectedGuide ? 'page' : undefined
                      }
                      activeOptions={{ exact: true }}
                      className={rowClass(agent.id === props.selectedGuide)}
                    >
                      <AgentIcon id={agent.id} />
                      <span className='truncate'>{agent.name}</span>
                    </Link>
                  ))}
                </CollapsibleContent>
              </Collapsible>
            )
          })}
          <div className='pt-1'>
            <div className='mb-2 flex min-h-6 items-center justify-between gap-1 px-2'>
              <h2 className='text-muted-foreground text-xs font-semibold'>
                {t('Model APIs')}
              </h2>
              {filtered && (
                <Button
                  size='xs'
                  variant='ghost'
                  onClick={() => {
                    props.onSearchChange('')
                    props.onVendorChange('')
                    props.onCategoryChange('')
                  }}
                >
                  {t('Clear filters')}
                </Button>
              )}
            </div>
            {props.loading && <Skeleton className='h-32 w-full' />}
            {props.failed && (
              <ErrorState
                className='min-h-0 p-2 [&_button]:border-0'
                title={t('Unable to load model documentation')}
                onRetry={props.onRetry}
              />
            )}
            {props.groups.length > 0 && (
              <div className='mb-3 grid grid-cols-2 gap-1.5 px-1'>
                <CatalogFilter
                  label={t('Filter by provider')}
                  all={t('All providers')}
                  value={props.vendor}
                  values={vendors}
                  onChange={props.onVendorChange}
                />
                <CatalogFilter
                  label={t('Filter by model category')}
                  all={t('All categories')}
                  value={props.category}
                  values={kinds}
                  labels={categories}
                  onChange={props.onCategoryChange}
                />
              </div>
            )}
            {Array.from(byVendor, ([vendor, docs]) => (
              <div key={vendor} className='mt-3'>
                <div className='mb-1 flex items-center gap-2 px-2 text-xs font-medium'>
                  <span aria-hidden>
                    {getLobeIcon(
                      vendor === 'VolcEngine' ? 'Volcengine.Color' : vendor,
                      16
                    )}
                  </span>
                  <span className='truncate'>{vendor}</span>
                  <span className='text-muted-foreground ml-auto text-[11px]'>
                    {t('{{count}} models', { count: docs.length })}
                  </span>
                </div>
                {docs.map((doc) => (
                  <Link
                    key={doc.model}
                    to='/model-docs'
                    search={{ slug: doc.slug }}
                    title={doc.model}
                    data-testid={`model-doc-${doc.model}`}
                    onClick={props.onSelect}
                    activeOptions={{ exact: true }}
                    aria-current={
                      doc.model === props.selectedModel ? 'page' : undefined
                    }
                    className={rowClass(doc.model === props.selectedModel)}
                  >
                    <FileText
                      aria-hidden
                      className='size-3.5 shrink-0 opacity-65'
                    />
                    <span className='min-w-0 truncate'>{doc.title}</span>
                  </Link>
                ))}
              </div>
            ))}
            {!props.loading && !props.failed && matches.length === 0 && (
              <p
                role='status'
                className='text-muted-foreground px-2 py-4 text-xs'
              >
                {t('No model documents found')}
              </p>
            )}
          </div>
        </div>
      </ScrollArea>
    </nav>
  )
}
