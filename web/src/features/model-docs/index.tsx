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
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { BookOpen, PanelLeftOpen } from '@/components/icons'
import { PublicLayout } from '@/components/layout'
import { PageTransition } from '@/components/page-transition'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { useMediaQuery } from '@/hooks/use-media-query'

import { agents } from './agents'
import { getModelDocumentCatalog } from './api'
import { ModelDocSidebar } from './components/model-doc-sidebar'
import { ModelDocViewer } from './components/model-doc-viewer'
import type { ModelDocumentGroup } from './types'

export function ModelDocs() {
  const { t } = useTranslation()
  const { guide, slug } = useSearch({ from: '/model-docs/' })
  const navigate = useNavigate({ from: '/model-docs/' })
  const desktop = useMediaQuery('(min-width: 1024px)')
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [vendor, setVendor] = useState('')
  const [category, setCategory] = useState('')
  const catalog = useQuery({
    queryKey: ['model-docs'],
    queryFn: getModelDocumentCatalog,
    staleTime: 5 * 60 * 1000,
  })
  const groups = useMemo(() => {
    const byModel = new Map<string, ModelDocumentGroup>()
    for (const doc of catalog.data?.data ?? []) {
      const group = byModel.get(doc.model)
      if (group) group.variants.push(doc)
      else byModel.set(doc.model, { model: doc.model, variants: [doc] })
    }
    return [...byModel.values()]
  }, [catalog.data])

  const selected = slug
    ? catalog.data?.data.find((doc) => doc.slug === slug)
    : catalog.data?.data[0]
  const group = groups.find((item) => item.model === selected?.model)
  const agent =
    agents.find((item) => item.id === guide) ??
    (!selected && !catalog.isLoading && (!slug || catalog.isError)
      ? agents[0]
      : undefined)
  const sidebar = (
    <ModelDocSidebar
      groups={groups}
      loading={catalog.isLoading}
      failed={catalog.isError}
      onRetry={() => void catalog.refetch()}
      search={search}
      vendor={vendor}
      category={category}
      onSearchChange={setSearch}
      onVendorChange={setVendor}
      onCategoryChange={setCategory}
      selectedGuide={agent?.id}
      selectedModel={agent ? undefined : selected?.model}
      onSelect={() => setOpen(false)}
    />
  )
  const menu = !desktop && (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger
        render={
          <Button
            variant='ghost'
            size='icon'
            aria-label={t('Developer docs')}
          />
        }
      >
        <PanelLeftOpen aria-hidden />
      </SheetTrigger>
      <SheetContent side='left' className='w-[min(90vw,320px)] gap-0 border-0'>
        <SheetTitle className='sr-only'>{t('Developer docs')}</SheetTitle>
        {sidebar}
      </SheetContent>
    </Sheet>
  )

  return (
    <PublicLayout
      showMainContainer={false}
      className='[&_.studio-header-nav]:max-w-[1560px]! [&_.studio-header-nav]:px-4 sm:[&_.studio-header-nav]:px-6'
    >
      <PageTransition className='fixed inset-x-0 top-14 bottom-0 sm:top-16'>
        <main className='mx-auto flex size-full max-w-[1560px]'>
          {desktop && (
            <aside className='flex w-66 shrink-0 flex-col xl:w-72'>
              {sidebar}
            </aside>
          )}
          {agent || (selected && group) ? (
            <ModelDocViewer
              key={agent ? `guide-${agent.id}` : `model-${selected?.slug}`}
              menu={menu}
              agent={agent}
              document={agent ? undefined : selected}
              variants={group?.variants ?? []}
              onModeChange={(value) =>
                void navigate({ search: { slug: value } })
              }
            />
          ) : (
            <div className='min-w-0 flex-1 overflow-auto p-4 sm:p-7'>
              {menu}
              {catalog.isLoading && (
                <div
                  role='status'
                  aria-label={t('Loading...')}
                  className='space-y-4'
                >
                  <Skeleton className='h-8 w-1/3' />
                  <Skeleton className='h-4 w-3/4' />
                  <Skeleton className='h-60 w-full' />
                </div>
              )}
              {!catalog.isLoading && (
                <EmptyState
                  icon={BookOpen}
                  title={t('No model documents found')}
                  description={t(
                    'Try another provider, category, or search term.'
                  )}
                />
              )}
            </div>
          )}
        </main>
      </PageTransition>
    </PublicLayout>
  )
}
