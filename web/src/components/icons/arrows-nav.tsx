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
import { StudioSvg } from './studio-svg'
import {
  PUDDLE_ROUND,
  PUDDLE_SM,
  STUDIO_TINT,
  type StudioIconProps,
} from './types'

export function ArrowDown(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M12 5.2 C11.9 9.5 11.9 14.3 12 18.6' />
      <path d='M6.8 13.6 C8.6 15.5 10.3 17.2 12 18.8 C13.7 17.2 15.4 15.5 17.2 13.6' />
    </StudioSvg>
  )
}

export function ArrowDownRight(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M7.2 7.2 C10.4 10.3 13.6 13.5 16.8 16.8' />
      <path d='M16.9 9.2 C17 11.8 17 14.4 16.9 16.9 C14.4 17 11.8 17 9.2 16.9' />
    </StudioSvg>
  )
}

export function ArrowDownToLine(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M12 4.6 C11.9 8.5 11.9 12.2 12 15.8' />
      <path d='M7.2 11.5 C8.8 13.2 10.4 14.7 12 16.1 C13.6 14.7 15.2 13.2 16.8 11.5' />
      <path d='M5.2 19.6 C9.6 19.4 14.4 19.4 18.8 19.6' />
    </StudioSvg>
  )
}

export function ArrowLeft(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M18.8 12 C14.5 11.9 9.7 11.9 5.4 12' />
      <path d='M10.4 6.8 C8.5 8.6 6.8 10.3 5.2 12 C6.8 13.7 8.5 15.4 10.4 17.2' />
    </StudioSvg>
  )
}

export function ArrowLeftRight(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M8.4 4.8 C6.9 6.3 5.7 7.4 4.6 8.5 C5.7 9.6 6.9 10.7 8.4 12.1' />
      <path d='M4.8 8.5 C9.4 8.3 14.5 8.3 19.2 8.5' />
      <path d='M15.6 11.9 C17.1 13.3 18.3 14.4 19.4 15.5 C18.3 16.6 17.1 17.7 15.6 19.2' />
      <path d='M19.2 15.5 C14.6 15.7 9.5 15.7 4.8 15.5' />
    </StudioSvg>
  )
}

export function ArrowRight(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M5.2 12 C9.5 11.9 14.3 11.9 18.6 12' />
      <path d='M13.6 6.8 C15.5 8.6 17.2 10.3 18.8 12 C17.2 13.7 15.5 15.4 13.6 17.2' />
    </StudioSvg>
  )
}

export function ArrowRightLeft(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M15.6 4.8 C17.1 6.3 18.3 7.4 19.4 8.5 C18.3 9.6 17.1 10.7 15.6 12.1' />
      <path d='M4.8 8.5 C9.4 8.3 14.5 8.3 19.2 8.5' />
      <path d='M8.4 11.9 C6.9 13.3 5.7 14.4 4.6 15.5 C5.7 16.6 6.9 17.7 8.4 19.2' />
      <path d='M19.2 15.5 C14.6 15.7 9.5 15.7 4.8 15.5' />
    </StudioSvg>
  )
}

export function ArrowUp(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M12 18.8 C11.9 14.5 11.9 9.7 12 5.4' />
      <path d='M6.8 10.4 C8.6 8.5 10.3 6.8 12 5.2 C13.7 6.8 15.4 8.5 17.2 10.4' />
    </StudioSvg>
  )
}

export function ArrowUpCircle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M12 16 C11.9 13.4 11.9 10.9 12 8.3' />
      <path d='M8.5 11.4 C9.7 10.2 10.8 9.1 12 8.1 C13.2 9.1 14.3 10.2 15.5 11.4' />
    </StudioSvg>
  )
}

export function ArrowUpDown(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M5 8.1 C6.2 6.8 7.3 5.6 8.4 4.6 C9.5 5.6 10.6 6.8 11.8 8.1' />
      <path d='M8.4 4.8 C8.3 9.4 8.3 14.4 8.4 19.1' />
      <path d='M12.2 15.9 C13.4 17.2 14.5 18.4 15.6 19.4 C16.7 18.4 17.8 17.2 19 15.9' />
      <path d='M15.6 4.9 C15.7 9.6 15.7 14.6 15.6 19.2' />
    </StudioSvg>
  )
}

export function ArrowUpFromLine(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.emeraldSoft} />
      <path d='M12 16 C11.9 12.1 11.9 8.4 12 4.8' />
      <path d='M7.2 9.1 C8.8 7.4 10.4 5.9 12 4.5 C13.6 5.9 15.2 7.4 16.8 9.1' />
      <path d='M5.2 19.6 C9.6 19.4 14.4 19.4 18.8 19.6' />
    </StudioSvg>
  )
}

export function ArrowUpRight(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M7.2 16.8 C10.4 13.6 13.6 10.4 16.8 7.2' />
      <path d='M9.2 7.1 C11.8 7 14.4 7 16.9 7.1 C17 9.6 17 12.2 16.9 14.8' />
    </StudioSvg>
  )
}

export function ChevronDown(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M6.4 9.2 C8.4 11.3 10.2 13.3 12 15.1 C13.8 13.3 15.6 11.3 17.6 9.2' />
    </StudioSvg>
  )
}

export function ChevronLeft(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M14.8 6.4 C12.7 8.4 10.7 10.2 8.9 12 C10.7 13.8 12.7 15.6 14.8 17.6' />
    </StudioSvg>
  )
}

export function ChevronRight(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M9.2 6.4 C11.3 8.4 13.3 10.2 15.1 12 C13.3 13.8 11.3 15.6 9.2 17.6' />
    </StudioSvg>
  )
}

export function ChevronUp(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M6.4 14.8 C8.4 12.7 10.2 10.7 12 8.9 C13.8 10.7 15.6 12.7 17.6 14.8' />
    </StudioSvg>
  )
}

export function ChevronsLeft(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M11.4 7.1 C9.6 8.8 8 10.4 6.4 12 C8 13.6 9.6 15.2 11.4 16.9' />
      <path d='M17.2 7.1 C15.4 8.8 13.8 10.4 12.2 12 C13.8 13.6 15.4 15.2 17.2 16.9' />
    </StudioSvg>
  )
}

export function ChevronsRight(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.skySoft} />
      <path d='M6.8 7.1 C8.6 8.8 10.2 10.4 11.8 12 C10.2 13.6 8.6 15.2 6.8 16.9' />
      <path d='M12.6 7.1 C14.4 8.8 16 10.4 17.6 12 C16 13.6 14.4 15.2 12.6 16.9' />
    </StudioSvg>
  )
}

export function ChevronsUpDown(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.indigoSoft} />
      <path d='M7.4 9.1 C9 7.6 10.5 6.2 12 4.8 C13.5 6.2 15 7.6 16.6 9.1' />
      <path d='M7.4 14.9 C9 16.4 10.5 17.8 12 19.2 C13.5 17.8 15 16.4 16.6 14.9' />
    </StudioSvg>
  )
}

export function ExternalLink(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.3 7.6 C5.4 6.5 6.2 5.8 7.6 5.8 L11.5 5.8 L18.2 12.5 L18.2 16.7 C18.2 18.1 17.3 18.9 15.8 19 L7.4 19 C6 18.9 5.2 18 5.2 16.5 Z'
        className={STUDIO_TINT.skySoft}
      />
      <path d='M11.6 5.8 C9.8 5.8 8.2 5.8 7.1 5.9 C5.9 6 5.2 6.8 5.2 8.1 C5.1 11 5.1 14 5.2 16.7 C5.3 18.1 6.2 18.9 7.6 19 C10.4 19.1 13.3 19.1 16 19 C17.3 18.9 18.1 18.1 18.2 16.7 C18.2 15.4 18.2 13.9 18.2 12.4' />
      <path d='M14.2 4.6 C16 4.5 17.7 4.5 19.3 4.6 C19.4 6.2 19.4 7.9 19.3 9.7' />
      <path d='M10.4 13.6 C13.4 10.5 16.3 7.6 19.2 4.7' />
    </StudioSvg>
  )
}

export function Home(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 11.4 C7.4 7.8 9.8 5.6 12 4.2 C14.3 5.7 16.9 7.9 19.8 11.3 C19.3 11.7 18.6 11.8 18.1 11.8 L18 18.4 C18 19.5 17.2 20.1 16 20.1 L8.2 20.1 C6.9 20.1 6.1 19.4 6.1 18.2 L6 11.8 C5.3 11.8 4.7 11.7 4.2 11.4 Z'
        className={STUDIO_TINT.skySoft}
      />
      <path d='M3.8 11.6 C7 8.1 9.7 5.5 12 4.1 C14.5 5.6 17.1 8.1 20.2 11.4' />
      <path d='M6.1 10.7 C6 13.7 6.1 16.3 6.2 18.4 C6.3 19.5 7.1 20.1 8.3 20.1 L15.8 20 C17 20 17.8 19.3 17.9 18.2 C18 16.1 18 13.5 17.9 10.8' />
      <path d='M10.1 20 C10 17.6 10.2 15.8 10.4 15.1 C10.7 14.3 13.3 14.3 13.6 15.1 C13.9 15.9 14 17.6 13.9 20' />
      <path d='M16.2 6.6 L16.2 4.6 C16.2 4.2 16.8 4.1 17.5 4.2 L17.6 7.8' />
      <path d='M17.2 2.7 C17.6 2.1 18.4 2.1 18.7 2.6' strokeWidth='1.4' />
    </StudioSvg>
  )
}

export function Menu(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M4.8 7.2 C9.5 7 14.5 7 19.2 7.2' />
      <path d='M4.8 12 C9.5 11.9 14.5 11.9 19.2 12' />
      <path d='M4.8 16.8 C9.5 17 14.5 17 19.2 16.8' />
    </StudioSvg>
  )
}

export function Move(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M12 4.2 C11.9 9.3 11.9 14.7 12 19.8' />
      <path d='M4.2 12 C9.3 11.9 14.7 11.9 19.8 12' />
      <path d='M9.5 6.6 C10.4 5.7 11.2 4.9 12 4.1 C12.8 4.9 13.6 5.7 14.5 6.6' />
      <path d='M9.5 17.4 C10.4 18.3 11.2 19.1 12 19.9 C12.8 19.1 13.6 18.3 14.5 17.4' />
      <path d='M6.6 9.5 C5.7 10.4 4.9 11.2 4.1 12 C4.9 12.8 5.7 13.6 6.6 14.5' />
      <path d='M17.4 9.5 C18.3 10.4 19.1 11.2 19.9 12 C19.1 12.8 18.3 13.6 17.4 14.5' />
    </StudioSvg>
  )
}

export function PanelLeftOpen(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.2 C4.5 4.8 5.5 4.1 7.2 4.1 C10.5 4 13.7 4 16.8 4.1 C18.5 4.2 19.5 5 19.6 6.4 C19.8 9.8 19.8 14.2 19.6 17.6 C19.5 19 18.5 19.8 16.8 19.9 C13.7 20 10.5 20 7.2 19.9 C5.5 19.8 4.5 19 4.4 17.6 C4.2 14.2 4.2 9.8 4.4 6.2 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M9.3 4.3 C9.2 9.4 9.2 14.6 9.3 19.7' />
      <path d='M13.4 9.5 C14.4 10.4 15.2 11.2 16 12 C15.2 12.8 14.4 13.6 13.4 14.5' />
    </StudioSvg>
  )
}

export function SidebarLeft(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.2 C4.5 4.8 5.5 4.1 7.2 4.1 C10.5 4 13.7 4 16.8 4.1 C18.5 4.2 19.5 5 19.6 6.4 C19.8 9.8 19.8 14.2 19.6 17.6 C19.5 19 18.5 19.8 16.8 19.9 C13.7 20 10.5 20 7.2 19.9 C5.5 19.8 4.5 19 4.4 17.6 C4.2 14.2 4.2 9.8 4.4 6.2 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M9.3 4.3 C9.2 9.4 9.2 14.6 9.3 19.7' />
      <path d='M6.5 8.5 L7.2 8.5' strokeWidth='1.55' />
      <path d='M6.5 11.8 L7.2 11.8' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function RefreshCcw(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M19.4 11.2 C19 7.2 15.8 4.3 11.8 4.4 C8.7 4.5 6.3 6.3 5.1 8.8' />
      <path d='M4.8 5.2 C4.8 6.5 4.8 7.8 4.9 9 C6.1 9 7.4 9 8.7 8.9' />
      <path d='M4.6 12.8 C5 16.8 8.2 19.7 12.2 19.6 C15.3 19.5 17.7 17.7 18.9 15.2' />
      <path d='M19.2 18.8 C19.2 17.5 19.2 16.2 19.1 15 C17.9 15 16.6 15 15.3 15.1' />
    </StudioSvg>
  )
}

export function RefreshCw(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M4.6 11.2 C5 7.2 8.2 4.3 12.2 4.4 C15.3 4.5 17.7 6.3 18.9 8.8' />
      <path d='M19.2 5.2 C19.2 6.5 19.2 7.8 19.1 9 C17.9 9 16.6 9 15.3 8.9' />
      <path d='M19.4 12.8 C19 16.8 15.8 19.7 11.8 19.6 C8.7 19.5 6.3 17.7 5.1 15.2' />
      <path d='M4.8 18.8 C4.8 17.5 4.8 16.2 4.9 15 C6.1 15 7.4 15 8.7 15.1' />
    </StudioSvg>
  )
}

export function RotateCcw(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.amberSoft} />
      <path d='M4.8 12.2 C5 16.4 8.2 19.5 12.4 19.4 C16.6 19.3 19.6 16.1 19.5 11.9 C19.4 7.7 16.2 4.6 12 4.7 C9.3 4.8 7 6.1 5.6 8.3' />
      <path d='M5 4.8 C5 6.1 5 7.3 5.1 8.6 C6.4 8.6 7.6 8.6 8.9 8.5' />
    </StudioSvg>
  )
}

export function RotateCw(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.amberSoft} />
      <path d='M19.2 12.2 C19 16.4 15.8 19.5 11.6 19.4 C7.4 19.3 4.4 16.1 4.5 11.9 C4.6 7.7 7.8 4.6 12 4.7 C14.7 4.8 17 6.1 18.4 8.3' />
      <path d='M19 4.8 C19 6.1 19 7.3 18.9 8.6 C17.6 8.6 16.4 8.6 15.1 8.5' />
    </StudioSvg>
  )
}
