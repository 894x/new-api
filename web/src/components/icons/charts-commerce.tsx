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
import { PUDDLE_ROUND, STUDIO_TINT, type StudioIconProps } from './types'

export function Activity(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M3.8 12.2 L7.2 12.2 L9.7 5.4 L14.1 18.6 L16.7 12.2 L20.2 12.2' />
    </StudioSvg>
  )
}

export function AreaChart(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.6 17.6 L5.6 13.4 L9.8 9.2 L13.8 12.4 L18.6 7.4 L18.6 17.6 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M4.6 4.4 C4.5 9.2 4.5 14 4.6 18.6 C9.6 18.8 14.6 18.8 19.6 18.6' />
    </StudioSvg>
  )
}

export function BarChart3(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.2 12.6 C6.3 11.7 7 11.4 8 11.4 L8.6 11.4 C9.6 11.4 10.1 11.8 10.2 12.7 L10.2 18.4 L6.2 18.4 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M10.8 7.5 C10.9 6.6 11.5 6.2 12.5 6.2 L13.1 6.2 C14.1 6.2 14.6 6.7 14.7 7.6 L14.7 18.4 L10.8 18.4 Z'
        className={STUDIO_TINT.indigo}
      />
      <path
        d='M15.4 10.2 C15.5 9.3 16.1 8.9 17.1 8.9 L17.7 8.9 C18.7 8.9 19.2 9.4 19.3 10.3 L19.3 18.4 L15.4 18.4 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M4.3 4.4 C4.2 9.3 4.2 14.1 4.3 18.6 C9.4 18.8 14.6 18.8 19.8 18.6' />
    </StudioSvg>
  )
}

export function Building2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.4 5.5 C6.5 4.4 7.3 3.9 8.7 3.9 L15.3 3.9 C16.7 3.9 17.5 4.4 17.6 5.5 L17.6 19.8 L6.4 19.8 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M3.6 19.8 C9.2 19.6 14.8 19.6 20.4 19.8' />
      <path d='M9.6 8 L10.6 8' strokeWidth='1.65' />
      <path d='M13.4 8 L14.4 8' strokeWidth='1.65' />
      <path d='M9.6 11.6 L10.6 11.6' strokeWidth='1.65' />
      <path d='M13.4 11.6 L14.4 11.6' strokeWidth='1.65' />
      <path d='M10.4 19.7 L10.4 16 C10.5 15.2 11.1 14.8 12 14.8 C12.9 14.8 13.5 15.2 13.6 16 L13.6 19.7' />
    </StudioSvg>
  )
}

export function ChartColumn(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M7.8 11.8 L10.5 11.8 L10.5 18.2 L7.8 18.2 Z'
        className={STUDIO_TINT.tealSoft}
      />
      <path
        d='M12.2 7.2 L15 7.2 L15 18.2 L12.2 18.2 Z'
        className={STUDIO_TINT.indigoSoft}
      />
      <path
        d='M16.6 13.6 L19.2 13.6 L19.2 18.2 L16.6 18.2 Z'
        className={STUDIO_TINT.skySoft}
      />
      <path d='M4.4 4.3 C4.3 9.2 4.3 14 4.4 18.6 C9.4 18.8 14.6 18.8 19.8 18.6' />
      <path d='M9.1 15.6 C9 13.7 9 12.1 9.1 10.6' />
      <path d='M13.5 15.6 C13.4 12.1 13.4 9.2 13.5 6.8' />
      <path d='M17.9 15.6 C17.8 14.3 17.8 13.2 17.9 12.2' />
    </StudioSvg>
  )
}

export function ChartNoAxesCombined(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 13.2 L9.4 8.6 L13.8 11.4 L19.4 5.8 L19.4 19.2 L4.6 19.2 Z'
        className={STUDIO_TINT.violetSoft}
      />
      <path d='M4.4 12.4 L9.3 7.8 L13.6 10.6 L19.5 4.8' />
      <path d='M15.8 4.8 L19.6 4.7 L19.5 8.5' />
      <path d='M6.2 19.3 L6.2 15.6' />
      <path d='M10.1 19.3 L10.1 13.1' />
      <path d='M14 19.3 L14 14.4' />
      <path d='M17.9 19.3 L17.9 11.4' />
    </StudioSvg>
  )
}

export function CircleDollarSign(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.emerald}
      />
      <path
        d='M14.5 9.1 C14.1 8 13.1 7.6 11.8 7.6 C10.2 7.6 9.3 8.4 9.4 9.5 C9.5 10.7 10.6 11.1 12.2 11.6 C13.9 12.1 14.9 12.7 14.8 14 C14.7 15.3 13.6 16.1 11.8 16.1 C10.4 16.1 9.5 15.5 9.1 14.6'
        strokeWidth='1.6'
      />
      <path d='M12 6.2 L12 17.6' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function Coins(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='9.3' cy='9.3' r='5.1' className={STUDIO_TINT.amber} />
      <path
        d='M15.6 9.7 C18.2 10.2 20 12.4 19.9 15.1 C19.8 17.9 17.6 20 14.8 20 C12.2 20 10.2 18.2 9.8 15.7'
        className={STUDIO_TINT.amber}
      />
      <path d='M9.3 7.1 L9.3 11.5' strokeWidth='1.5' />
      <path d='M15.1 13.4 L15.1 16.7' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function CreditCard(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.7 7.8 C3.8 6.4 4.8 5.6 6.6 5.6 C10.2 5.4 13.8 5.4 17.4 5.6 C19.2 5.7 20.2 6.5 20.3 7.9 C20.5 10.7 20.5 13.4 20.3 16.2 C20.2 17.6 19.2 18.4 17.4 18.5 C13.8 18.7 10.2 18.7 6.6 18.5 C4.8 18.4 3.8 17.6 3.7 16.2 C3.5 13.4 3.5 10.7 3.7 7.8 Z'
        className={STUDIO_TINT.teal}
      />
      <path d='M3.8 10.1 C9.3 9.9 14.7 9.9 20.2 10.1' />
      <path d='M7.2 14.6 C8.7 14.5 10.1 14.5 11.4 14.6' strokeWidth='1.65' />
    </StudioSvg>
  )
}

export function Crown(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 9.6 C5.8 11.3 7.1 12.1 8.2 11.7 C9.6 11.1 10.7 8.9 12 6.6 C13.3 8.9 14.4 11.1 15.8 11.7 C16.9 12.1 18.2 11.3 19.8 9.6 C19.5 12.8 19 15.6 18.4 17.9 C16.1 18.6 14 18.9 12 18.9 C10 18.9 7.9 18.6 5.6 17.9 C5 15.6 4.5 12.8 4.2 9.6 Z'
        className={STUDIO_TINT.amber}
      />
      <circle cx='3.9' cy='7.8' r='1.1' className={STUDIO_TINT.amberAccent} />
      <circle cx='12' cy='4.8' r='1.2' className={STUDIO_TINT.amberAccent} />
      <circle cx='20.1' cy='7.8' r='1.1' className={STUDIO_TINT.amberAccent} />
      <path d='M7.2 15.4 C9.6 15.9 14.4 15.9 16.8 15.4' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function DollarSign(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M12 3.8 C11.9 9.2 11.9 14.8 12 20.2' />
      <path d='M16.1 7.8 C15.3 6.3 13.8 5.6 11.8 5.7 C9.4 5.8 7.8 7.1 7.9 8.9 C8 10.8 9.7 11.5 12.2 12.1 C14.9 12.7 16.5 13.6 16.4 15.5 C16.3 17.4 14.5 18.6 11.8 18.6 C9.8 18.6 8.3 17.8 7.6 16.4' />
    </StudioSvg>
  )
}

export function Gauge(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 16.6 C3.4 13 4.6 8.7 7.9 6.4 C11.2 4.1 15.8 4.8 18.4 8 C20.3 10.4 20.6 13.7 19.4 16.6 C14.8 18 9.2 18 4.6 16.6 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M12 14.4 L15.8 9.8' />
      <circle cx='12' cy='14.4' r='1.4' fill='currentColor' stroke='none' />
      <path d='M7.2 11.2 L8.3 11.7' strokeWidth='1.45' />
      <path d='M12 7.4 L12 8.6' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function Gift(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 9.5 L19.4 9.5 L19.4 12.4 L18.4 12.4 L18.3 18.1 C18.2 19.3 17.4 20 15.9 20.1 L8.1 20.1 C6.6 20 5.8 19.3 5.7 18.1 L5.6 12.4 L4.6 12.4 Z'
        className={STUDIO_TINT.rose}
      />
      <path d='M4.6 12.4 L19.4 12.4' />
      <path d='M12 9.5 L12 20' />
      <path
        d='M12 9.4 C10.6 7.5 9.1 6.3 7.8 6.4 C6.5 6.5 6.2 7.8 7.1 8.8 C7.8 9.4 9.7 9.5 12 9.4 Z'
        className={STUDIO_TINT.pink}
      />
      <path
        d='M12 9.4 C13.4 7.5 14.9 6.3 16.2 6.4 C17.5 6.5 17.8 7.8 16.9 8.8 C16.2 9.4 14.3 9.5 12 9.4 Z'
        className={STUDIO_TINT.pink}
      />
    </StudioSvg>
  )
}

export function Landmark(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.1 8.9 C6.8 7.2 9.4 5.7 12 4.3 C14.6 5.7 17.2 7.2 19.9 8.9 L4.1 8.9 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M6.5 9.2 L6.5 17.4' />
      <path d='M10.2 9.2 L10.2 17.4' />
      <path d='M13.8 9.2 L13.8 17.4' />
      <path d='M17.5 9.2 L17.5 17.4' />
      <path d='M3.8 19.6 C9.2 19.4 14.8 19.4 20.2 19.6' />
      <path d='M4.8 17.4 C9.6 17.2 14.4 17.2 19.2 17.4' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function PieChart(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4.1 C16.5 4.2 20 7.7 19.9 12.2 C19.8 16.6 16.3 20 11.9 19.9 C7.5 19.8 4 16.3 4.1 11.9 C4.2 8.1 7.1 4.9 10.9 4.2'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M12 4.1 C15.7 4.2 19.1 7.1 19.8 11 L12 11.8 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M12 4.1 L12 12 L19.8 11.2' />
    </StudioSvg>
  )
}

export function Receipt(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5 C5.8 4.1 6.5 3.7 7.8 3.7 L16.2 3.7 C17.5 3.7 18.2 4.1 18.3 5 L18.3 19.6 L16.1 18.1 L14 19.6 L12 18.1 L10 19.6 L7.9 18.1 L5.7 19.6 Z'
        className={STUDIO_TINT.teal}
      />
      <path d='M8.8 8.4 C10.9 8.2 13.1 8.2 15.2 8.4' strokeWidth='1.55' />
      <path d='M8.8 11.8 C10.9 11.7 13.1 11.7 15.2 11.8' strokeWidth='1.55' />
      <path d='M8.8 15.1 C10.4 15 11.8 15 13.2 15.1' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Sigma(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M17.8 6.4 C17.6 5.4 17 4.9 15.8 4.9 L6.4 4.9 L12.4 12 L6.4 19.1 L15.8 19.1 C17 19.1 17.6 18.6 17.8 17.6' />
    </StudioSvg>
  )
}

export function TrendingDown(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.roseSoft} />
      <path d='M4 7.6 L9.5 13.1 L13.4 9.4 L19.8 15.8' />
      <path d='M15 15.9 L19.9 15.9 L19.9 11' />
    </StudioSvg>
  )
}

export function TrendingUp(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M4 16.4 L9.5 10.9 L13.4 14.6 L19.8 8.2' />
      <path d='M15 8.1 L19.9 8.1 L19.9 13' />
    </StudioSvg>
  )
}

export function Trophy(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M7.2 4.8 L16.8 4.8 C16.9 8.2 16.6 10.8 15.4 12.6 C14.5 13.9 13.3 14.6 12 14.6 C10.7 14.6 9.5 13.9 8.6 12.6 C7.4 10.8 7.1 8.2 7.2 4.8 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M7.1 6.7 L4.6 6.7 C4.4 8.9 5.3 10.8 7.6 11.4' />
      <path d='M16.9 6.7 L19.4 6.7 C19.6 8.9 18.7 10.8 16.4 11.4' />
      <path d='M12 14.7 L12 18.8' />
      <path d='M8.1 19.4 C10.6 19.2 13.4 19.2 15.9 19.4' />
    </StudioSvg>
  )
}

export function Wallet(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 7.4 C4.3 6 5.3 5.2 7 5.2 L16.8 5.2 C18.2 5.3 19.1 6 19.2 7.3 L19.2 17.2 C19.1 18.6 18.2 19.4 16.6 19.5 L6.8 19.5 C5.2 19.4 4.3 18.6 4.2 17.2 C4 13.9 4 10.7 4.2 7.4 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M4.4 7.7 C5.2 6.8 6.3 6.5 8 6.5 L15.4 6.5' strokeWidth='1.45' />
      <path
        d='M14.8 10.7 L19.7 10.7 C20.3 10.8 20.6 11.2 20.6 11.9 L20.6 14.1 C20.6 14.8 20.3 15.2 19.7 15.3 L14.8 15.3 C13.7 15.2 13.1 14.4 13.1 13 C13.1 11.6 13.7 10.8 14.8 10.7 Z'
        className={STUDIO_TINT.teal}
      />
      <circle cx='15.8' cy='13' r='0.9' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function WalletCards(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 8.4 C4.3 7.1 5.2 6.4 6.8 6.4 L17.2 6.4 C18.8 6.5 19.7 7.2 19.8 8.5 C20 11.4 20 14.3 19.8 17.2 C19.7 18.6 18.8 19.3 17.2 19.4 L6.8 19.4 C5.2 19.3 4.3 18.6 4.2 17.2 C4 14.3 4 11.4 4.2 8.4 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M6.3 6.3 C6.7 5.1 7.6 4.5 9.1 4.5 L16.2 4.5 C17.4 4.6 18.1 5.2 18.4 6.3' />
      <path d='M4.3 11.3 C9.4 11.1 14.6 11.1 19.7 11.3' />
      <path d='M9.2 15.2 C11.1 15.1 12.9 15.1 14.8 15.2' strokeWidth='1.6' />
    </StudioSvg>
  )
}
