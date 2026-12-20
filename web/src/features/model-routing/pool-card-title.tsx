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
import { TruncatedText } from '@/components/truncated-text'
import { CardTitle } from '@/components/ui/card'
import { getModelIcon } from '@/lib/lobe-icon'

export function PoolCardTitle(props: { model: string; targetLabel?: string }) {
  const icon = getModelIcon({ model_name: props.model }, 20)
  return (
    <CardTitle className='flex min-w-0 items-start gap-1.5 text-base'>
      {icon && (
        <span
          aria-hidden='true'
          className='flex h-[1.375em] shrink-0 items-center'
        >
          {icon}
        </span>
      )}
      <div className='min-w-0'>
        <TruncatedText text={props.model} maxWidth='max-w-full' />
        {props.targetLabel && (
          <span className='text-muted-foreground block text-xs font-normal wrap-anywhere'>
            {props.targetLabel}
          </span>
        )}
      </div>
    </CardTitle>
  )
}
