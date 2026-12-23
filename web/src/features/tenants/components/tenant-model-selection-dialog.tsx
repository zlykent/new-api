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
import { Check, ChevronDown, Minus, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { getLobeIcon } from '@/lib/lobe-icon'
import { resolveModelProvider } from '@/lib/model-provider'
import { cn } from '@/lib/utils'

type TenantModelSelectionDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  models: string[]
  selected: string[]
  onConfirm: (models: string[]) => void
}

type ModelGroup = {
  key: string
  label: string
  icon: string | null
  models: string[]
}

type ModelProviderGroupProps = {
  group: ModelGroup
  selected: Set<string>
  collapsed: boolean
  onCollapsedChange: (collapsed: boolean) => void
  onToggle: (model: string) => void
  onRemove: (model: string) => void
  onSetGroupSelected: (models: string[], selected: boolean) => void
}

function ModelProviderGroup(props: ModelProviderGroupProps) {
  const { t } = useTranslation()
  const label = props.group.label || t('Other')
  const selectedCount = props.group.models.filter((model) =>
    props.selected.has(model)
  ).length
  const allSelected =
    props.group.models.length > 0 && selectedCount === props.group.models.length
  const collapseLabel = props.collapsed
    ? t('Expand {{category}}', { category: label })
    : t('Collapse {{category}}', { category: label })
  const batchLabel = allSelected
    ? t('Remove all models in {{category}}', { category: label })
    : t('Select all models in {{category}}', { category: label })

  return (
    <section aria-label={label}>
      <Collapsible
        open={!props.collapsed}
        onOpenChange={(open) => props.onCollapsedChange(!open)}
        className='grid gap-1'
      >
        <div className='flex items-center gap-1 pr-1'>
          <CollapsibleTrigger
            render={
              <Button
                type='button'
                variant='ghost'
                size='sm'
                aria-label={collapseLabel}
                className='text-muted-foreground hover:text-foreground h-7 min-w-0 flex-1 justify-start gap-1.5 px-2 font-medium hover:bg-transparent aria-expanded:bg-transparent dark:hover:bg-transparent'
              />
            }
          >
            <ChevronDown
              className={cn(
                'size-3.5 shrink-0 transition-transform',
                props.collapsed && '-rotate-90'
              )}
              aria-hidden='true'
            />
            {props.group.icon ? (
              <span
                className='flex size-4 shrink-0 items-center justify-center'
                aria-hidden='true'
              >
                {getLobeIcon(props.group.icon, 14)}
              </span>
            ) : null}
            <span className='text-foreground truncate text-xs'>{label}</span>
            <Badge
              variant='secondary'
              className='h-4 shrink-0 px-1.5 text-[10px] tabular-nums'
            >
              {props.group.models.length}
            </Badge>
          </CollapsibleTrigger>
          <Button
            type='button'
            variant='ghost'
            size='icon-xs'
            className='text-muted-foreground hover:text-foreground shrink-0'
            aria-label={batchLabel}
            title={batchLabel}
            onClick={() =>
              props.onSetGroupSelected(props.group.models, !allSelected)
            }
          >
            {allSelected ? (
              <Minus aria-hidden='true' />
            ) : (
              <Plus aria-hidden='true' />
            )}
          </Button>
        </div>
        <CollapsibleContent>
          <ul className='border-border ml-3 grid gap-0.5 border-l pl-2'>
            {props.group.models.map((model) => {
              const isSelected = props.selected.has(model)
              return (
                <li key={model} className='flex min-w-0 items-center gap-1'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    aria-pressed={isSelected}
                    className={cn(
                      'h-8 min-w-0 flex-1 justify-start gap-2 px-2 font-normal',
                      isSelected && 'bg-primary/10 hover:bg-primary/15'
                    )}
                    onClick={() => props.onToggle(model)}
                  >
                    <span
                      className='min-w-0 flex-1 truncate text-left text-xs font-medium'
                      title={model}
                    >
                      {model}
                    </span>
                    <span
                      className='flex size-4 shrink-0 items-center justify-center'
                      aria-hidden='true'
                    >
                      {isSelected ? (
                        <Check className='text-primary size-3.5' />
                      ) : (
                        <Plus className='text-muted-foreground size-3.5' />
                      )}
                    </span>
                  </Button>
                  {isSelected ? (
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-xs'
                      className='text-muted-foreground hover:text-foreground shrink-0'
                      aria-label={t('Remove {{value}}', { value: model })}
                      onClick={() => props.onRemove(model)}
                    >
                      <Minus aria-hidden='true' />
                    </Button>
                  ) : null}
                </li>
              )
            })}
          </ul>
        </CollapsibleContent>
      </Collapsible>
    </section>
  )
}

// 租户策略模型选择弹窗：已选与未选模型同屏展示，按供应商分组，确认后才写回表单。
export function TenantModelSelectionDialog(
  props: TenantModelSelectionDialogProps
) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState(props.selected)
  const [search, setSearch] = useState('')
  const [wasOpen, setWasOpen] = useState(props.open)
  const [collapsedGroups, setCollapsedGroups] = useState<Set<string>>(
    () => new Set()
  )

  // 每次打开时从表单当前值重新生成草稿，取消或关闭弹窗会丢弃未确认的修改。
  if (props.open !== wasOpen) {
    setWasOpen(props.open)
    if (props.open) {
      setDraft([...props.selected])
      setSearch('')
      setCollapsedGroups(new Set())
    }
  }

  const allModels = useMemo(() => {
    const seen = new Set<string>()
    const merged: string[] = []
    for (const model of [...props.models, ...props.selected, ...draft]) {
      if (!model || seen.has(model)) continue
      seen.add(model)
      merged.push(model)
    }
    return merged
  }, [draft, props.models, props.selected])
  const selectedSet = useMemo(() => new Set(draft), [draft])

  const trimmedSearch = search.trim()
  const query = trimmedSearch.toLowerCase()
  const canAddCustom =
    trimmedSearch.length > 0 &&
    !allModels.some((model) => model.toLowerCase() === query)

  const groups = useMemo(() => {
    const keyword = search.trim().toLowerCase()
    const grouped = new Map<string, ModelGroup>()
    for (const model of allModels) {
      if (keyword && !model.toLowerCase().includes(keyword)) continue
      const provider = resolveModelProvider(model)
      const key = provider?.name ?? 'other'
      let group = grouped.get(key)
      if (!group) {
        group = {
          key,
          label: provider?.label ?? provider?.name ?? '',
          icon: provider?.icon ?? null,
          models: [],
        }
        grouped.set(key, group)
      }
      group.models.push(model)
    }
    return [...grouped.values()].sort((a, b) => {
      if (a.key === 'other') return 1
      if (b.key === 'other') return -1
      return a.label.localeCompare(b.label)
    })
  }, [allModels, search])

  const toggleModel = (model: string) => {
    setDraft((prev) =>
      prev.includes(model)
        ? prev.filter((item) => item !== model)
        : [...prev, model]
    )
  }

  const removeModel = (model: string) => {
    setDraft((prev) => prev.filter((item) => item !== model))
  }

  const setGroupCollapsed = (key: string, collapsed: boolean) => {
    setCollapsedGroups((prev) => {
      const next = new Set(prev)
      if (collapsed) {
        next.add(key)
      } else {
        next.delete(key)
      }
      return next
    })
  }

  const setGroupSelected = (models: string[], selected: boolean) => {
    setDraft((prev) => {
      if (selected) {
        const next = [...prev]
        const seen = new Set(next)
        for (const model of models) {
          if (seen.has(model)) continue
          seen.add(model)
          next.push(model)
        }
        return next
      }
      const groupModels = new Set(models)
      return prev.filter((model) => !groupModels.has(model))
    })
  }

  const addCustomModel = () => {
    if (!canAddCustom) return
    setDraft((prev) =>
      prev.some((item) => item.toLowerCase() === query)
        ? prev
        : [...prev, trimmedSearch]
    )
    setSearch('')
    setCollapsedGroups(new Set())
  }

  const confirm = () => {
    props.onConfirm([...draft])
    props.onOpenChange(false)
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Sync models')}
      description={t('{{count}} selected models', {
        count: draft.length,
      })}
      contentClassName='sm:max-w-xl'
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={confirm}>
            {t('Apply')}
          </Button>
        </>
      }
    >
      <div className='grid gap-3'>
        <div className='flex flex-wrap items-center gap-2'>
          <Input
            value={search}
            onChange={(event) => {
              setSearch(event.target.value)
              // 搜索条件变化时展开所有命中分组，避免结果被折叠状态隐藏。
              setCollapsedGroups(new Set())
            }}
            onKeyDown={(event) => {
              if (event.key === 'Enter' && canAddCustom) {
                event.preventDefault()
                addCustomModel()
              }
            }}
            placeholder={t('Search models...')}
            aria-label={t('Search models...')}
            className='min-w-0 flex-1'
          />
          <Button
            type='button'
            variant='outline'
            disabled={draft.length === 0}
            onClick={() => setDraft([])}
          >
            {t('Remove all models')}
          </Button>
        </div>
        {canAddCustom ? (
          <Button
            type='button'
            variant='outline'
            size='sm'
            className='justify-self-start'
            onClick={addCustomModel}
          >
            {t('Add "{{value}}"', { value: trimmedSearch })}
          </Button>
        ) : null}
        <div className='max-h-80 overflow-y-auto rounded-lg border p-2'>
          {groups.length === 0 ? (
            <p className='text-muted-foreground px-2 py-6 text-center text-sm'>
              {allModels.length === 0
                ? t('No models available')
                : t('No matching items')}
            </p>
          ) : (
            <div className='grid gap-3'>
              {groups.map((group) => (
                <ModelProviderGroup
                  key={group.key}
                  group={group}
                  selected={selectedSet}
                  collapsed={collapsedGroups.has(group.key)}
                  onCollapsedChange={(collapsed) =>
                    setGroupCollapsed(group.key, collapsed)
                  }
                  onToggle={toggleModel}
                  onRemove={removeModel}
                  onSetGroupSelected={setGroupSelected}
                />
              ))}
            </div>
          )}
        </div>
      </div>
    </Dialog>
  )
}
