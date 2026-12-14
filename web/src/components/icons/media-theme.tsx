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
import { STUDIO_TINT, type StudioIconProps } from './types'

export function CameraIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 9.4 C4.3 8.1 5.2 7.4 6.7 7.4 L8.4 7.4 L9.8 5.2 L14.2 5.2 L15.6 7.4 L17.3 7.4 C18.8 7.4 19.7 8.1 19.8 9.4 C20 12 20 14.6 19.8 17.2 C19.7 18.5 18.8 19.2 17.3 19.3 L6.7 19.3 C5.2 19.2 4.3 18.5 4.2 17.2 C4 14.6 4 12 4.2 9.4 Z'
        className={STUDIO_TINT.sky}
      />
      <circle cx='12' cy='13.2' r='3.1' className={STUDIO_TINT.indigo} />
    </StudioSvg>
  )
}

export function ImageIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.2 C4.5 4.8 5.5 4.1 7.2 4.1 C10.5 4 13.7 4 16.8 4.1 C18.5 4.2 19.5 5 19.6 6.4 C19.8 9.8 19.8 14.2 19.6 17.6 C19.5 19 18.5 19.8 16.8 19.9 C13.7 20 10.5 20 7.2 19.9 C5.5 19.8 4.5 19 4.4 17.6 C4.2 14.2 4.2 9.8 4.4 6.2 Z'
        className={STUDIO_TINT.violet}
      />
      <circle cx='9' cy='9.2' r='1.5' className={STUDIO_TINT.amber} />
      <path d='M5 18.5 L9.8 13.5 L12.9 16.3 L15.6 13.1 L19.2 17.6' />
    </StudioSvg>
  )
}

export function Laptop(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.4 6.7 C5.5 5.6 6.3 5 7.8 5 L16.2 5 C17.7 5 18.5 5.6 18.6 6.7 L18.6 15.2 L5.4 15.2 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M3.2 18.2 C3.4 16.7 4.2 15.9 5.6 15.8 L18.4 15.8 C19.8 15.9 20.6 16.7 20.8 18.2 C15 18.6 9 18.6 3.2 18.2 Z'
        className={STUDIO_TINT.indigo}
      />
    </StudioSvg>
  )
}

export function MicIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M9 6.6 C9.1 4.8 10.3 3.8 12 3.8 C13.7 3.8 14.9 4.8 15 6.6 L15 11.8 C14.9 13.6 13.7 14.6 12 14.6 C10.3 14.6 9.1 13.6 9 11.8 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M6.4 11.4 C6.4 14.8 8.8 17.2 12 17.2 C15.2 17.2 17.6 14.8 17.6 11.4' />
      <path d='M12 17.3 L12 20.4' />
      <path d='M9.2 20.4 L14.8 20.4' />
    </StudioSvg>
  )
}

export function Monitor(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4 6.2 C4.1 4.9 5.1 4.2 6.8 4.2 C10.3 4 13.7 4 17.2 4.2 C18.9 4.3 19.9 5 20 6.3 C20.2 9.1 20.2 11.9 20 14.6 C19.9 15.9 18.9 16.6 17.2 16.7 C13.7 16.9 10.3 16.9 6.8 16.7 C5.1 16.6 4.1 15.9 4 14.6 C3.8 11.9 3.8 9.1 4 6.2 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M12 16.8 L12 20' />
      <path d='M8.4 20.1 C10.8 19.9 13.2 19.9 15.6 20.1' />
    </StudioSvg>
  )
}

export function Moon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M19.4 14.6 C17.6 18.1 13.6 20 9.8 19.2 C5.8 18.3 3.4 14.4 4.2 10.4 C4.9 7.1 7.6 4.6 11 4.2 C9.5 6.8 9.8 10.2 12.1 12.5 C14.1 14.5 16.9 15.1 19.4 14.6 Z'
        className={STUDIO_TINT.indigo}
      />
    </StudioSvg>
  )
}

export function MoonStar(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M19.2 14.8 C17.4 18.2 13.5 20 9.8 19.2 C5.9 18.3 3.6 14.5 4.4 10.6 C5.1 7.4 7.7 4.9 11 4.5 C9.6 7 9.9 10.3 12.1 12.5 C14 14.4 16.8 15.1 19.2 14.8 Z'
        className={STUDIO_TINT.indigo}
      />
      <path
        d='M17.2 4.6 C17.5 5.9 18.1 6.5 19.4 6.8 C18.1 7.1 17.5 7.7 17.2 9 C16.9 7.7 16.3 7.1 15 6.8 C16.3 6.5 16.9 5.9 17.2 4.6 Z'
        className={STUDIO_TINT.amber}
        strokeWidth='1.35'
      />
    </StudioSvg>
  )
}

export function Music(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d='M9.4 17.2 L9.4 6.4 L18.6 4.6 L18.6 15.4' />
      <circle cx='6.8' cy='17.6' r='2.6' className={STUDIO_TINT.pink} />
      <circle cx='16' cy='15.8' r='2.6' className={STUDIO_TINT.violet} />
      <path d='M9.4 9.7 L18.6 7.9' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function PaintBucket(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M11.6 4.4 L18.2 11 C19.1 11.9 19.1 13.2 18.2 14.1 L13.1 19.2 C12.2 20.1 10.9 20.1 10 19.2 L4.8 14 C3.9 13.1 3.9 11.8 4.8 10.9 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M10.4 3.4 L13.2 6.2' />
      <path
        d='M19.2 15.2 C19.2 15.2 21 17.4 21 18.8 C21 19.8 20.2 20.5 19.2 20.5 C18.2 20.5 17.4 19.8 17.4 18.8 C17.4 17.4 19.2 15.2 19.2 15.2 Z'
        className={STUDIO_TINT.sky}
        strokeWidth='1.5'
      />
    </StudioSvg>
  )
}

export function Paintbrush(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M18.6 4.1 C19.4 4.1 20.1 4.7 20.1 5.6 C20.1 7.6 16.4 11.8 12.6 15.2 L9.6 12.2 C13 8.4 17.1 4.1 18.6 4.1 Z'
        className={STUDIO_TINT.amber}
      />
      <path
        d='M9.4 12.4 C7.7 12.6 6.4 13.7 6.1 15.4 C5.9 16.7 5.2 17.6 4 18.2 C5.6 19.6 8.2 20 10.2 18.9 C11.8 18 12.6 16.5 12.4 14.9 Z'
        className={STUDIO_TINT.pink}
      />
    </StudioSvg>
  )
}

export function Palette(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.8 20.2 7.1 20.2 11.2 C20.2 13.3 18.8 14.6 16.9 14.6 L15.2 14.6 C14.1 14.6 13.4 15.4 13.6 16.5 C13.9 17.8 13.2 19.8 11.4 20.1 C6.8 20.5 3.6 16.6 3.8 11.8 C4 7.3 7.4 3.8 12 3.8 Z'
        className={STUDIO_TINT.violet}
      />
      <circle cx='8.4' cy='9.2' r='1.1' fill='currentColor' stroke='none' />
      <circle cx='12' cy='7.4' r='1.1' fill='currentColor' stroke='none' />
      <circle cx='15.6' cy='9.4' r='1.1' fill='currentColor' stroke='none' />
      <circle cx='7.9' cy='13.2' r='1.1' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Pause(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.3 6.2 C6.4 5.2 7 4.7 8.1 4.7 L9.3 4.7 C10.3 4.8 10.8 5.3 10.9 6.3 L10.9 17.7 C10.8 18.7 10.3 19.2 9.3 19.3 L8.1 19.3 C7 19.3 6.4 18.8 6.3 17.8 Z'
        className={STUDIO_TINT.amber}
      />
      <path
        d='M13.1 6.3 C13.2 5.3 13.7 4.8 14.7 4.7 L15.9 4.7 C17 4.7 17.6 5.2 17.7 6.2 L17.7 17.8 C17.6 18.8 17 19.3 15.9 19.3 L14.7 19.3 C13.7 19.2 13.2 18.7 13.1 17.7 Z'
        className={STUDIO_TINT.amber}
      />
    </StudioSvg>
  )
}

export function Play(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.8 5.7 C6.9 4.6 7.8 4.2 8.9 4.8 C12.4 6.8 15.8 8.8 18.8 10.7 C19.7 11.3 19.7 12.7 18.8 13.3 C15.8 15.2 12.4 17.2 8.9 19.2 C7.8 19.8 6.9 19.4 6.8 18.3 C6.6 14.1 6.6 9.9 6.8 5.7 Z'
        className={STUDIO_TINT.emerald}
      />
    </StudioSvg>
  )
}

export function ScreenShareIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4 6.2 C4.1 4.9 5.1 4.2 6.8 4.2 L17.2 4.2 C18.9 4.3 19.9 5 20 6.3 L20 14.6 C19.9 15.9 18.9 16.6 17.2 16.7 L6.8 16.7 C5.1 16.6 4.1 15.9 4 14.6 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M12 16.8 L12 20' />
      <path d='M8.4 20.1 L15.6 20.1' />
      <path d='M9.4 12.4 C9.8 10.4 11.4 9.5 14.6 9.5' strokeWidth='1.55' />
      <path d='M12.6 7.6 L14.8 9.5 L12.6 11.4' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Smartphone(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.8 5.2 C6.9 4.1 7.7 3.6 9.3 3.6 L14.7 3.6 C16.3 3.6 17.1 4.1 17.2 5.2 C17.4 9.7 17.4 14.3 17.2 18.8 C17.1 19.9 16.3 20.4 14.7 20.4 L9.3 20.4 C7.7 20.4 6.9 19.9 6.8 18.8 C6.6 14.3 6.6 9.7 6.8 5.2 Z'
        className={STUDIO_TINT.sky}
      />
      <circle cx='12' cy='17.6' r='0.9' fill='currentColor' stroke='none' />
      <path d='M10.4 6.4 L13.6 6.4' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function Sun(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='12' r='4.2' className={STUDIO_TINT.amber} />
      <path d='M12 3.3 L12 5.2' />
      <path d='M12 18.8 L12 20.7' />
      <path d='M3.3 12 L5.2 12' />
      <path d='M18.8 12 L20.7 12' />
      <path d='M5.9 5.9 L7.3 7.3' />
      <path d='M16.7 16.7 L18.1 18.1' />
      <path d='M18.1 5.9 L16.7 7.3' />
      <path d='M7.3 16.7 L5.9 18.1' />
    </StudioSvg>
  )
}

export function Video(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.9 8 C4 6.8 4.9 6.1 6.4 6.1 L13.2 6.1 C14.7 6.2 15.5 6.9 15.6 8.1 C15.8 10.7 15.8 13.3 15.6 15.9 C15.5 17.1 14.7 17.8 13.2 17.9 L6.4 17.9 C4.9 17.8 4 17.1 3.9 15.9 C3.7 13.3 3.7 10.7 3.9 8 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M15.7 10.4 L19.6 7.8 C20.1 7.5 20.5 7.8 20.5 8.5 L20.5 15.5 C20.5 16.2 20.1 16.5 19.6 16.2 L15.7 13.6 Z'
        className={STUDIO_TINT.pink}
      />
    </StudioSvg>
  )
}

export function Wand2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 17.4 L15.4 6.6 C16.1 5.9 17.2 5.9 17.8 6.6 C18.5 7.2 18.5 8.3 17.8 9 L7 19.8 C6.3 20.5 5.2 20.5 4.6 19.8 C3.9 19.2 3.9 18.1 4.6 17.4 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M13.4 8.6 L15.8 11' strokeWidth='1.5' />
      <path d='M8.5 4.1 L8.5 6.8' strokeWidth='1.45' />
      <path d='M7.2 5.4 L9.8 5.4' strokeWidth='1.45' />
      <path d='M19.2 13.2 L19.2 15.6' strokeWidth='1.45' />
      <path d='M18 14.4 L20.4 14.4' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function WandSparkles(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 17.4 L15.4 6.6 C16.1 5.9 17.2 5.9 17.8 6.6 C18.5 7.2 18.5 8.3 17.8 9 L7 19.8 C6.3 20.5 5.2 20.5 4.6 19.8 C3.9 19.2 3.9 18.1 4.6 17.4 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M13.4 8.6 L15.8 11' strokeWidth='1.5' />
      <path
        d='M8.4 3.8 C8.7 5.2 9.3 5.8 10.7 6.1 C9.3 6.4 8.7 7 8.4 8.4 C8.1 7 7.5 6.4 6.1 6.1 C7.5 5.8 8.1 5.2 8.4 3.8 Z'
        className={STUDIO_TINT.amber}
        strokeWidth='1.35'
      />
      <circle
        cx='19'
        cy='15'
        r='1.1'
        className={STUDIO_TINT.sky}
        strokeWidth='1.35'
      />
    </StudioSvg>
  )
}
