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
import {
  Children,
  isValidElement,
  useState,
  type ReactElement,
  type ReactNode,
} from 'react'

import { TabsList } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'

import { Main } from './main'
import { PageFooterProvider } from './page-footer'

type SlotProps = { children?: ReactNode }
type HeaderSlotProps = SlotProps & { className?: string }

function SectionPageLayoutTitle(_props: HeaderSlotProps) {
  return null
}
SectionPageLayoutTitle.displayName = 'SectionPageLayout.Title'

function SectionPageLayoutActions(_props: HeaderSlotProps) {
  return null
}
SectionPageLayoutActions.displayName = 'SectionPageLayout.Actions'

function SectionPageTabList(props: { label: string; children: ReactNode }) {
  return (
    <TabsList
      aria-label={props.label}
      className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto max-sm:*:px-1.5'
    >
      {props.children}
    </TabsList>
  )
}

function SectionPageLayoutContent(_props: SlotProps) {
  return null
}
SectionPageLayoutContent.displayName = 'SectionPageLayout.Content'

function SectionPageLayoutBreadcrumb(_props: SlotProps) {
  return null
}
SectionPageLayoutBreadcrumb.displayName = 'SectionPageLayout.Breadcrumb'

export type SectionPageLayoutProps = {
  children: ReactNode
  width?: 'standard' | 'wide' | 'extra-wide' | 'full'
  fixedContent?: boolean
}

export function SectionPageLayout(props: SectionPageLayoutProps) {
  const [footerContainer, setFooterContainer] = useState<HTMLDivElement | null>(
    null
  )

  const width = props.width ?? 'extra-wide'
  const centered = width !== 'full'
  const container = cn(
    centered && 'mx-auto w-full min-w-0',
    width === 'standard' && 'max-w-4xl',
    width === 'wide' && 'max-w-7xl',
    width === 'extra-wide' && 'max-w-[1600px]'
  )
  const inset = 'px-4 sm:px-6 lg:px-8'

  let title: ReactNode = null
  let actions: ReactNode = null
  let titleClassName: string | undefined
  let actionsClassName: string | undefined
  let content: ReactNode = null
  let breadcrumb: ReactNode = null

  Children.forEach(props.children, (node) => {
    if (!isValidElement(node)) return
    const child = node as ReactElement<HeaderSlotProps>
    if (child.type === SectionPageLayoutTitle) {
      title = child.props.children
      titleClassName = child.props.className
    } else if (child.type === SectionPageLayoutActions) {
      actions = child.props.children
      actionsClassName = child.props.className
    } else if (child.type === SectionPageLayoutContent) {
      content = child.props.children
    } else if (child.type === SectionPageLayoutBreadcrumb) {
      breadcrumb = child.props.children
    }
  })

  return (
    <PageFooterProvider container={footerContainer}>
      <Main>
        <div
          className={cn(container, inset, 'shrink-0 pt-2 pb-3 sm:pt-1 sm:pb-2')}
        >
          {breadcrumb != null && (
            <div className='mb-2 sm:mb-2.5'>{breadcrumb}</div>
          )}
          <header className='flex flex-wrap items-center justify-end gap-x-3 gap-y-2 sm:gap-x-4'>
            <div
              className={cn(
                'min-w-0',
                centered ? 'flex-auto' : 'flex-1',
                titleClassName
              )}
            >
              <h2
                className={cn(
                  'text-xl font-bold tracking-[-0.025em] text-[var(--studio-foreground)]',
                  centered ? 'wrap-anywhere' : 'truncate'
                )}
              >
                {title}
              </h2>
            </div>
            {actions != null && (
              <div
                className={cn(
                  'flex max-w-full shrink-0 flex-wrap items-center justify-end gap-2 empty:hidden sm:gap-x-2.5',
                  actionsClassName
                )}
              >
                {actions}
              </div>
            )}
          </header>
        </div>

        <div
          className={cn(
            'min-h-0 flex-1 pt-1 sm:pt-0.5',
            !centered && inset,
            props.fixedContent
              ? 'overflow-hidden pb-4 sm:pb-2'
              : 'overflow-auto pb-6 sm:pb-4'
          )}
        >
          {centered ? (
            <div className={cn(container, inset, 'h-full')}>{content}</div>
          ) : (
            content
          )}
        </div>

        <div
          ref={setFooterContainer}
          className={cn(
            container,
            inset,
            'shrink-0 py-2.5 empty:hidden sm:py-2'
          )}
        />
      </Main>
    </PageFooterProvider>
  )
}

SectionPageLayout.Title = SectionPageLayoutTitle
SectionPageLayout.Actions = SectionPageLayoutActions
SectionPageLayout.TabList = SectionPageTabList
SectionPageLayout.Content = SectionPageLayoutContent
SectionPageLayout.Breadcrumb = SectionPageLayoutBreadcrumb
