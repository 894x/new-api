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
import { memo, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ArrowRight, Code2 } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ModelCard } from '@/features/pricing/components/model-card'
import { ENDPOINT_TYPES } from '@/features/pricing/constants'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import { parseTags } from '@/features/pricing/lib/filters'
import type { PricingModel } from '@/features/pricing/types'
import { ModelLink } from '@/features/rankings/components/entity-links'

import {
  STUDIO_MODELS,
  getProviderByModelId,
  type StudioProtocolId,
} from '../lib/studio-workbench'

const protocols = new Map<string, StudioProtocolId>([
  [ENDPOINT_TYPES.OPENAI, 'chat'],
  [ENDPOINT_TYPES.OPENAI_RESPONSE, 'responses'],
  [ENDPOINT_TYPES.ANTHROPIC, 'claude'],
  [ENDPOINT_TYPES.GEMINI, 'gemini'],
])

const selectionLimit = 6
const examples = new Set(STUDIO_MODELS.map((model) => model.id))

function previewProtocol(model: PricingModel) {
  if (!examples.has(model.model_name)) return
  const preferred = getProviderByModelId(model.model_name).defaultProtocol
  const available = model.supported_endpoint_types?.map((type) =>
    protocols.get(type)
  )
  if (!available?.length || available.includes(preferred)) return preferred
  return available.find(Boolean)
}

function featuredModels(models: PricingModel[]) {
  const categories: Record<
    'text' | 'code' | 'image' | 'video' | 'audio' | 'embeddings' | 'other',
    PricingModel[]
  > = {
    text: [],
    code: [],
    image: [],
    video: [],
    audio: [],
    embeddings: [],
    other: [],
  }
  const ordered = models
    .filter((model) => model.model_name?.trim())
    .sort(
      (a, b) =>
        Number(examples.has(b.model_name)) -
          Number(examples.has(a.model_name)) ||
        a.model_name.localeCompare(b.model_name)
    )
  for (const model of ordered) {
    const endpoints = model.supported_endpoint_types ?? []
    const outputs = model.output_modalities ?? []
    const tags = parseTags(model.tags).map((tag) => tag.toLowerCase())
    const image =
      outputs.includes('image') ||
      endpoints.includes(ENDPOINT_TYPES.IMAGE_GENERATION) ||
      tags.some((tag) => ['image', '绘图', '图像', '图片'].includes(tag))
    const video =
      outputs.includes('video') ||
      endpoints.includes(ENDPOINT_TYPES.OPENAI_VIDEO) ||
      tags.some((tag) => ['video', '视频'].includes(tag))
    const audio =
      outputs.includes('audio') ||
      tags.some((tag) => ['audio', 'tts', '语音', '音频'].includes(tag))
    const embeddings =
      endpoints.includes(ENDPOINT_TYPES.EMBEDDINGS) ||
      model.capabilities?.includes('embeddings')
    const code =
      tags.some((tag) => ['code', 'coding', '编程', '代码'].includes(tag)) ||
      /(?:^|[-/_.])(codex|coder)(?:$|[-/_.])/i.test(model.model_name)
    if (code) categories.code.push(model)
    if (image) categories.image.push(model)
    if (video) categories.video.push(model)
    if (audio) categories.audio.push(model)
    if (embeddings) categories.embeddings.push(model)
    if (
      outputs.includes('text') ||
      tags.includes('text') ||
      tags.includes('文本')
    ) {
      categories.text.push(model)
      continue
    }
    if (image || video || audio || embeddings) continue
    if (
      code ||
      examples.has(model.model_name) ||
      endpoints.some((type) => protocols.has(type))
    ) {
      categories.text.push(model)
    } else {
      categories.other.push(model)
    }
  }

  // Show a mix of categories before filling the remaining slots.
  const featured = new Set<PricingModel>()
  for (const group of Object.values(categories)) {
    if (featured.size >= selectionLimit) break
    if (group.length) featured.add(group[0])
  }
  for (const model of ordered) {
    if (featured.size >= selectionLimit) break
    featured.add(model)
  }
  return { all: [...featured], ...categories }
}

function StudioModelExplorer(props: {
  onPreview: (modelId: string, protocol: StudioProtocolId) => void
}) {
  const { t } = useTranslation()
  const { models, priceRate, usdExchangeRate, error } = usePricingData(
    true,
    'catalog',
    { errorToast: false }
  )
  const groups = useMemo(() => featuredModels(models), [models])
  if (error || !groups.all.length) return null

  const labels = {
    all: t('All'),
    text: t('Text'),
    code: t('Programming'),
    image: t('Image'),
    video: t('Video'),
    audio: t('Audio'),
    embeddings: t('Embeddings'),
    other: t('Other'),
  }
  const categories = (Object.keys(groups) as (keyof typeof groups)[]).filter(
    (key) => groups[key].length
  )

  return (
    <section
      aria-labelledby='studio-models-title'
      className='relative z-2 mx-auto mt-3 scroll-mt-20 border-t border-[var(--studio-divider)] py-9 sm:py-12'
    >
      <div className='mb-5 flex flex-wrap items-center justify-between gap-3 backdrop-blur-md'>
        <h2
          id='studio-models-title'
          className='text-2xl font-semibold tracking-tight'
        >
          {t('Explore models')}
        </h2>
        <Link
          to='/pricing'
          className='inline-flex items-center gap-1.5 text-sm text-[var(--studio-text-secondary)] hover:text-[var(--studio-signal)]'
        >
          {t('View all models')} <ArrowRight aria-hidden className='size-4' />
        </Link>
      </div>
      <Tabs key={categories.join('-')} defaultValue='all' className='gap-5'>
        <TabsList
          aria-label={t('Filter by model category')}
          className='max-w-full flex-wrap justify-start backdrop-blur-md group-data-horizontal/tabs:h-auto'
        >
          {categories.map((key) => (
            <TabsTrigger
              key={key}
              value={key}
              className='h-8 flex-none px-2 text-[13px] sm:px-4 sm:text-sm'
            >
              {labels[key]}
            </TabsTrigger>
          ))}
        </TabsList>
        {categories.map((key) => (
          <TabsContent key={key} value={key}>
            <div className='grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3'>
              {groups[key].slice(0, selectionLimit).map((model) => {
                const protocol = previewProtocol(model)
                return (
                  <ModelCard
                    key={model.model_name}
                    model={model}
                    priceRate={priceRate}
                    usdExchangeRate={usdExchangeRate}
                    compactFooter={
                      <div className='flex min-h-8 w-full flex-wrap items-center justify-between gap-2'>
                        <ModelLink
                          modelName={model.model_name}
                          className='inline-flex items-center gap-1.5 text-sm no-underline hover:text-[var(--studio-signal)]'
                        >
                          {t('Details')}
                          <span className='sr-only'> {model.model_name}</span>
                          <ArrowRight aria-hidden className='size-3.5' />
                        </ModelLink>
                        {protocol && (
                          <Button
                            variant='secondary'
                            size='sm'
                            onClick={() =>
                              props.onPreview(model.model_name, protocol)
                            }
                          >
                            <Code2 aria-hidden />
                            {t('Code samples')}
                            <span className='sr-only'> {model.model_name}</span>
                          </Button>
                        )}
                      </div>
                    }
                  />
                )
              })}
            </div>
          </TabsContent>
        ))}
      </Tabs>
    </section>
  )
}

export default memo(StudioModelExplorer)
