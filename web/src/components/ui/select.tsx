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
'use client'

import { Combobox as ComboboxPrimitive } from '@base-ui/react/combobox'
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { ChevronsUpDown, Search } from '@/components/icons'
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxGroup,
  ComboboxInput,
  ComboboxItem,
  ComboboxLabel,
  ComboboxList,
  ComboboxSeparator,
  ComboboxValue,
} from '@/components/ui/combobox'
import { InputGroupAddon } from '@/components/ui/input-group'
import { cn } from '@/lib/utils'

type SelectProps<Value, Multiple extends boolean | undefined> = Omit<
  ComboboxPrimitive.Root.Props<Value, Multiple>,
  'items' | 'filter' | 'autoHighlight' | 'itemToStringLabel'
> & {
  items?: readonly { value: unknown; label: React.ReactNode }[]
}

const SelectLabels = React.createContext<ReadonlyMap<unknown, React.ReactNode>>(
  new Map()
)
const VisibleValues = React.createContext<ReadonlySet<unknown>>(new Set())

function labelText(node: React.ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(labelText).join('')
  if (
    React.isValidElement<{ children?: React.ReactNode; label?: string }>(node)
  ) {
    return node.props.label ?? labelText(node.props.children)
  }
  return ''
}

// Use the rendered options as the source of truth. Some selects omit items,
// or conditionally hide choices that are still present in their label map.
function collectOptions(
  children: React.ReactNode,
  labels: Map<unknown, React.ReactNode>
) {
  React.Children.forEach(children, (child) => {
    if (
      !React.isValidElement<{ value?: unknown; children?: React.ReactNode }>(
        child
      )
    ) {
      return
    }
    // Feature wrappers can forward the same value and children to SelectItem.
    if (child.type === SelectTrigger) return
    if ('value' in child.props) {
      labels.set(child.props.value, child.props.children)
    } else {
      collectOptions(child.props.children, labels)
    }
  })
}

function Select<Value, Multiple extends boolean | undefined = false>({
  items,
  children,
  ...props
}: SelectProps<Value, Multiple>) {
  const labels = new Map<unknown, React.ReactNode>()
  collectOptions(children, labels)
  const values = [...labels.keys()]
  const itemToStringLabel = (value: Value) =>
    labelText(labels.get(value)) || String(value)
  const displayLabels = items
    ? new Map(items.map((item) => [item.value, item.label]))
    : labels
  return (
    <SelectLabels.Provider value={displayLabels}>
      <Combobox<Value, Multiple>
        {...props}
        items={values}
        autoHighlight
        itemToStringLabel={itemToStringLabel}
        filter={(value, query) => {
          const term = query.trim().toLowerCase()
          return (
            (typeof value === 'string' && value.toLowerCase().includes(term)) ||
            itemToStringLabel(value).toLowerCase().includes(term)
          )
        }}
      >
        {children}
      </Combobox>
    </SelectLabels.Provider>
  )
}

function SelectGroup({ className, ...props }: ComboboxPrimitive.Group.Props) {
  return (
    <ComboboxGroup
      data-slot='select-group'
      className={cn('scroll-my-1', className)}
      {...props}
    />
  )
}

function SelectValue({
  className,
  children,
  placeholder,
  ...props
}: ComboboxPrimitive.Value.Props &
  Omit<React.ComponentProps<'span'>, 'children'>) {
  const labels = React.useContext(SelectLabels)
  return (
    <span
      data-slot='select-value'
      className={cn('flex min-w-0 flex-1 truncate text-left', className)}
      {...props}
    >
      <ComboboxValue>
        {children ??
          ((value: unknown) =>
            labels.get(value) ?? (value == null ? placeholder : String(value)))}
      </ComboboxValue>
    </span>
  )
}

function SelectTrigger({
  className,
  size = 'default',
  plain = false,
  children,
  ...props
}: ComboboxPrimitive.Trigger.Props & {
  size?: 'sm' | 'default'
  plain?: boolean
}) {
  if (plain) {
    return (
      <ComboboxPrimitive.Trigger className={className} {...props}>
        {children}
      </ComboboxPrimitive.Trigger>
    )
  }
  return (
    <ComboboxPrimitive.Trigger
      data-slot='select-trigger'
      data-size={size}
      className={cn(
        "border-input bg-card/75 focus-visible:border-[var(--studio-ring)]/55 focus-visible:ring-[var(--studio-ring)]/25 aria-invalid:border-destructive aria-invalid:ring-destructive/20 data-placeholder:text-muted-foreground dark:bg-card/55 dark:hover:bg-card/75 dark:aria-invalid:border-destructive/50 dark:aria-invalid:ring-destructive/40 flex w-fit items-center justify-between gap-1.5 rounded-xl border py-2 pr-2 pl-3 text-sm whitespace-nowrap transition-colors outline-none select-none focus-visible:ring-3 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:ring-3 data-[size=default]:h-8 data-[size=sm]:h-7 data-[size=sm]:rounded-lg *:data-[slot=select-value]:line-clamp-1 *:data-[slot=select-value]:flex *:data-[slot=select-value]:items-center *:data-[slot=select-value]:gap-1.5 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        className
      )}
      {...props}
    >
      {children}
      <ChevronsUpDown
        aria-hidden='true'
        className='text-muted-foreground pointer-events-none size-4'
      />
    </ComboboxPrimitive.Trigger>
  )
}

function SelectContent({
  className,
  children,
  align = 'center',
  sideOffset = 4,
  alignItemWithTrigger: _alignItemWithTrigger,
  ...props
}: React.ComponentProps<typeof ComboboxContent> & {
  // Kept for existing selects. Searchable popups always sit beside the trigger.
  alignItemWithTrigger?: boolean
}) {
  const { t } = useTranslation()
  const filtered = ComboboxPrimitive.useFilteredItems<unknown>()
  return (
    <ComboboxContent
      data-slot='select-content'
      align={align}
      sideOffset={sideOffset}
      aria-label={t('Search...')}
      className={cn(
        'flex min-w-44 flex-col rounded-2xl bg-[var(--studio-popover-glass-bg,var(--popover))] shadow-[var(--studio-popover-shadow)] ring-[var(--studio-divider)] backdrop-blur-xl',
        className
      )}
      {...props}
    >
      <ComboboxInput
        aria-label={t('Search...')}
        placeholder={t('Search...')}
        type='search'
        showTrigger={false}
        onKeyDown={(event) => {
          if (event.key !== 'Enter' || event.nativeEvent.isComposing) return
          // A search with no matches must not submit an enclosing form.
          if (!filtered.length) {
            event.preventDefault()
            event.preventBaseUIHandler()
          }
        }}
        className='shrink-0'
      >
        <InputGroupAddon align='inline-start' aria-hidden='true'>
          <Search />
        </InputGroupAddon>
      </ComboboxInput>
      <ComboboxEmpty>{t('No results found')}</ComboboxEmpty>
      <VisibleValues.Provider value={new Set(filtered)}>
        <ComboboxList className='min-h-0'>{children}</ComboboxList>
      </VisibleValues.Provider>
    </ComboboxContent>
  )
}

function SelectLabel(props: ComboboxPrimitive.GroupLabel.Props) {
  return <ComboboxLabel data-slot='select-label' {...props} />
}

function SelectItem({ children, ...props }: ComboboxPrimitive.Item.Props) {
  const visible = React.useContext(VisibleValues)
  if (!visible.has(props.value)) return null
  return (
    <ComboboxItem data-slot='select-item' {...props}>
      <span
        data-slot='select-item-text'
        className='flex min-w-0 flex-1 gap-2 wrap-anywhere'
      >
        {children}
      </span>
    </ComboboxItem>
  )
}

function SelectSeparator(props: ComboboxPrimitive.Separator.Props) {
  return <ComboboxSeparator data-slot='select-separator' {...props} />
}

export {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
}
