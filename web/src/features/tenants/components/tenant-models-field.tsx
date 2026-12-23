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
import { RefreshCw, X } from 'lucide-react'
import { useState } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { getLobeIcon } from '@/lib/lobe-icon'
import { resolveModelProvider } from '@/lib/model-provider'

import type { TenantPolicyFormValues } from '../lib'
import { TenantModelSelectionDialog } from './tenant-model-selection-dialog'

type TenantModelsFieldProps = {
  /** 当前用户可用的模型列表，用于同步模型弹窗展示可选模型。 */
  models: string[]
  disabled?: boolean
}

// 租户策略的模型限制字段：已选模型以列表展示，可通过“同步模型”弹窗集中选择。
export function TenantModelsField(props: TenantModelsFieldProps) {
  const { t } = useTranslation()
  const form = useFormContext<TenantPolicyFormValues>()
  const [dialogOpen, setDialogOpen] = useState(false)

  return (
    <FormField
      control={form.control}
      name='models'
      render={({ field }) => {
        const selected = Array.isArray(field.value) ? field.value : []
        return (
          <>
            <FormItem>
              <div className='flex items-center justify-between gap-2'>
                <FormLabel>{t('Models')}</FormLabel>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={props.disabled}
                  onClick={() => setDialogOpen(true)}
                >
                  <RefreshCw aria-hidden='true' />
                  {t('Sync models')}
                </Button>
              </div>
              <FormControl>
                <div className='bg-background max-h-48 overflow-y-auto rounded-md border'>
                  {selected.length === 0 ? (
                    <p className='text-muted-foreground px-3 py-2 text-xs'>
                      {t('All models')}
                    </p>
                  ) : (
                    <ul className='divide-y'>
                      {selected.map((model) => {
                        const provider = resolveModelProvider(model)
                        return (
                          <li
                            key={model}
                            className='flex min-w-0 items-center gap-2 px-3 py-1.5'
                          >
                            <span
                              className='flex size-4 shrink-0 items-center justify-center'
                              aria-hidden='true'
                            >
                              {provider?.icon
                                ? getLobeIcon(provider.icon, 16)
                                : null}
                            </span>
                            <span
                              className='min-w-0 flex-1 truncate text-xs font-medium'
                              title={model}
                            >
                              {model}
                            </span>
                            <Button
                              type='button'
                              variant='ghost'
                              size='icon-xs'
                              className='text-muted-foreground hover:text-foreground -my-0.5 shrink-0'
                              disabled={props.disabled}
                              aria-label={t('Remove {{value}}', {
                                value: model,
                              })}
                              onClick={() =>
                                field.onChange(
                                  selected.filter((item) => item !== model)
                                )
                              }
                            >
                              <X aria-hidden='true' />
                            </Button>
                          </li>
                        )
                      })}
                    </ul>
                  )}
                </div>
              </FormControl>
              <FormDescription>
                {t(
                  'Restrict this scope to the selected models. Leave empty to allow all models.'
                )}
              </FormDescription>
              <FormMessage />
            </FormItem>
            <TenantModelSelectionDialog
              open={dialogOpen}
              onOpenChange={setDialogOpen}
              models={props.models}
              selected={selected}
              onConfirm={field.onChange}
            />
          </>
        )
      }}
    />
  )
}
