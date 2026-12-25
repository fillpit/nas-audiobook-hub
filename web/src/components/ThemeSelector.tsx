import type { ReactNode } from 'react'
import { Monitor, Moon, Sun } from 'lucide-react'
import { useColorScheme, type ColorSchemePreference } from '../utils/theme'

interface ThemeSelectorProps {
  compact?: boolean
  className?: string
  onChange?: (next: ColorSchemePreference) => void
}

export function ThemeSelector({ compact = false, className = '', onChange }: ThemeSelectorProps) {
  const { preference, systemScheme, setPreference } = useColorScheme()

  const options: Array<{
    value: ColorSchemePreference
    label: string
    title: string
    icon: ReactNode
  }> = [
    {
      value: 'system',
      label: compact ? '自动' : `系统 (${systemScheme === 'dark' ? '暗' : '亮'})`,
      title: `跟随系统（当前为${systemScheme === 'dark' ? '深色' : '浅色'}）`,
      icon: <Monitor className="h-3.5 w-3.5" />,
    },
    {
      value: 'light',
      label: '浅色',
      title: '切换为浅色主题',
      icon: <Sun className="h-3.5 w-3.5" />,
    },
    {
      value: 'dark',
      label: '深色',
      title: '切换为深色主题',
      icon: <Moon className="h-3.5 w-3.5" />,
    },
  ]

  const handleSelect = (next: ColorSchemePreference) => {
    setPreference(next)
    onChange?.(next)
  }

  return (
    <div
      role="radiogroup"
      aria-label="界面主题"
      className={`inline-flex items-center gap-0.5 rounded-xl border border-sh-border bg-sh-recessed p-0.5 ${
        compact ? '' : 'w-full'
      } ${className}`}
    >
      {options.map((opt) => {
        const active = preference === opt.value
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={active}
            title={opt.title}
            onClick={() => handleSelect(opt.value)}
            className={`inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-[10px] text-[11px] font-medium transition ${
              compact ? 'px-2.5 py-1.5' : 'flex-1 px-2 py-1.5'
            } ${
              active
                ? 'border border-sh-border bg-sh-surface text-sh-heading shadow-sm'
                : 'border border-transparent text-sh-secondary hover:bg-sh-tint hover:text-sh-heading'
            }`}
          >
            <span className={active ? 'text-sh-accent' : ''}>{opt.icon}</span>
            <span className="truncate">{opt.label}</span>
          </button>
        )
      })}
    </div>
  )
}
