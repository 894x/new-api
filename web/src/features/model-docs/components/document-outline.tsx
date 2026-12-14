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
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { List } from '@/components/icons'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { cn } from '@/lib/utils'

export function DocumentOutline(props: {
  root: Document | HTMLElement
  compact: boolean
  updated?: string
}) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const [headings, setHeadings] = useState<
    { heading: HTMLElement; key: string }[]
  >([])
  const [active, setActive] = useState(0)
  const root = props.root

  useEffect(() => {
    const sections = [...root.querySelectorAll<HTMLElement>('h1,h2,h3')].filter(
      (item) =>
        item.textContent?.trim() &&
        !item.closest('[hidden], [aria-hidden="true"]')
    )
    const counts = new Map<string, number>()
    setHeadings(
      sections.map((heading) => {
        const text = heading.textContent ?? ''
        const occurrence = (counts.get(text) ?? 0) + 1
        counts.set(text, occurrence)
        return { heading, key: `${text}-${occurrence}` }
      })
    )
    const viewport = 'documentElement' in root ? root.documentElement : root
    const update = () => {
      const top = root === viewport ? viewport.getBoundingClientRect().top : 0
      const atEnd =
        viewport.scrollTop > 0 &&
        viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop < 2
      let current = sections.length - 1
      while (
        !atEnd &&
        current > 0 &&
        sections[current].getBoundingClientRect().top > top + 40
      ) {
        current--
      }
      setActive(Math.max(0, current))
    }
    update()
    root.addEventListener('scroll', update, { passive: true })
    return () => root.removeEventListener('scroll', update)
  }, [root, i18n.language])

  if (!headings.length && !props.updated) return null
  const title = t('On this page')
  const content = (
    <>
      {headings.length > 0 && (
        <nav aria-label={title}>
          {headings.map(({ heading, key }, index) => {
            const label =
              heading.tagName === 'H1' && index === 0
                ? t('Overview')
                : heading.textContent
            return (
              <Button
                key={key}
                variant='ghost'
                size='sm'
                className={cn(
                  'text-muted-foreground h-auto min-h-8 w-full justify-start border-0 py-1.5 pr-1 pl-3 text-left text-[13px] leading-5 font-normal whitespace-normal',
                  heading.tagName === 'H3' && 'pl-6 text-xs',
                  active === index &&
                    'bg-[var(--studio-signal)]/8 font-medium text-[var(--studio-signal)]'
                )}
                aria-current={active === index ? 'location' : undefined}
                onClick={() => {
                  if (index === 0 && heading.tagName === 'H1') {
                    const viewport =
                      'documentElement' in root ? root.documentElement : root
                    viewport.scrollTop = 0
                  } else {
                    heading.scrollIntoView({ block: 'start' })
                  }
                  setOpen(false)
                }}
              >
                <span className='min-w-0 [overflow-wrap:anywhere]'>
                  {label}
                </span>
              </Button>
            )
          })}
        </nav>
      )}
      {props.updated && (
        <p className='text-muted-foreground mt-5 pl-3 text-xs'>
          {t('Updated {{date}}', { date: props.updated })}
        </p>
      )}
    </>
  )
  if (props.compact) {
    return (
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetTrigger
          render={<Button size='icon' variant='ghost' aria-label={title} />}
        >
          <List aria-hidden />
        </SheetTrigger>
        <SheetContent className='overflow-auto border-0 p-5'>
          <SheetTitle>{title}</SheetTitle>
          {content}
        </SheetContent>
      </Sheet>
    )
  }
  return (
    <aside className='w-52 shrink-0 overflow-auto pt-7 pr-5 pl-2 2xl:w-60'>
      <div className='mb-3 flex items-center gap-2 text-[13px] font-semibold'>
        <List aria-hidden className='size-4' />
        {title}
      </div>
      {content}
    </aside>
  )
}
