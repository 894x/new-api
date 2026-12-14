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
import { memo, useId, type ReactNode } from 'react'

import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from '@/components/ui/card'
import { cn } from '@/lib/utils'

type SettingsCardProps = {
  title: string
  icon?: ReactNode
  rows?: boolean
  description?: string
  children: React.ReactNode
  className?: string
}

export const SettingsCard = memo(function SettingsCard({
  title,
  icon,
  rows,
  description,
  children,
  className,
}: SettingsCardProps) {
  const titleId = useId()
  return (
    <Card
      className={cn('sm:py-3', rows ? 'gap-0' : 'gap-3', className)}
      role='group'
      aria-labelledby={titleId}
    >
      <CardHeader className='pb-1'>
        <CardTitle
          id={titleId}
          className='flex items-center gap-2 text-[15px] font-semibold tracking-[-0.015em]'
        >
          {icon}
          {title}
        </CardTitle>
        {description && <CardDescription>{description}</CardDescription>}
      </CardHeader>
      <CardContent
        className={cn(
          rows &&
            'divide-y divide-[var(--studio-divider)] *:rounded-none *:py-2 *:last:pb-0'
        )}
      >
        {children}
      </CardContent>
    </Card>
  )
})
