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
import { useTranslation } from 'react-i18next'

import { Link2, MoreHorizontal } from '@/components/icons'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useMediaQuery } from '@/hooks/use-media-query'
import { useStatus } from '@/hooks/use-status'
import { publicFriendLinks } from '@/lib/friend-links'

export function FriendIcon(props: { src: string }) {
  return (
    <Avatar aria-hidden='true' className='size-5 rounded-sm after:hidden'>
      {props.src && (
        <AvatarImage
          src={props.src}
          alt=''
          referrerPolicy='no-referrer'
          className='rounded-sm object-contain'
        />
      )}
      <AvatarFallback className='bg-transparent'>
        <Link2 className='size-4' />
      </AvatarFallback>
    </Avatar>
  )
}

export function FriendLinks() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const wide = useMediaQuery('(min-width: 80rem)')
  const configured = publicFriendLinks.safeParse(status?.friend_links).data
  if (!configured?.length) return null
  const links = new Map(configured.map((link) => [JSON.stringify(link), link]))

  const slots = wide ? 3 : 1
  const visible = links.size > slots ? slots - 1 : links.size
  const entries = [...links]
  const overflow = entries.slice(visible)
  const menuLabel = visible ? t('More friend links') : t('Friend links')

  return (
    <div
      data-slot='friend-links'
      role='group'
      aria-label={t('Friend links')}
      className='flex shrink-0 items-center gap-0.5'
    >
      <TooltipProvider delay={150}>
        {entries.slice(0, visible).map(([key, link]) => (
          <Tooltip key={key}>
            <TooltipTrigger
              render={
                <a
                  href={link.url}
                  target='_blank'
                  rel='noopener noreferrer'
                  aria-label={link.tooltip}
                  className={buttonVariants({
                    variant: 'ghost',
                    size: 'icon',
                    className: 'rounded-full',
                  })}
                >
                  <FriendIcon src={link.icon_url} />
                </a>
              }
            />
            <TooltipContent side='bottom' className='max-w-64 wrap-anywhere'>
              {link.tooltip}
            </TooltipContent>
          </Tooltip>
        ))}
        {overflow.length > 0 && (
          <DropdownMenu modal={false} key={visible}>
            <DropdownMenuTrigger
              render={
                <Button
                  variant='ghost'
                  size='icon'
                  aria-label={menuLabel}
                  title={menuLabel}
                  className='rounded-full'
                />
              }
            >
              {visible ? <MoreHorizontal /> : <Link2 />}
            </DropdownMenuTrigger>
            <DropdownMenuContent
              align='end'
              className='w-56 max-w-(--available-width)'
            >
              {overflow.map(([key, link]) => (
                <DropdownMenuItem
                  key={key}
                  render={
                    <a
                      href={link.url}
                      target='_blank'
                      rel='noopener noreferrer'
                    />
                  }
                >
                  <FriendIcon src={link.icon_url} />
                  <span className='wrap-anywhere'>{link.tooltip}</span>
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </TooltipProvider>
    </div>
  )
}
