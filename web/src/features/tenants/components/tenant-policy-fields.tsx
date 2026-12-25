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
import { useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  SideDrawerSection,
  sideDrawerSwitchItemClassName,
} from '@/components/drawer-layout'
import { JsonCodeEditor } from '@/components/json-code-editor'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { getCurrencyLabel } from '@/lib/currency'
import { getEditableQuotaStep } from '@/lib/format'

import { useTenantModelNames } from '../hooks/use-tenant-models'
import type { TenantPolicyFormValues } from '../lib'
import { TenantModelsField } from './tenant-models-field'

type TenantPolicyFieldsProps = {
  enabled?: boolean
  policyDisabled?: boolean
}

export function TenantPolicyFields(props: TenantPolicyFieldsProps) {
  const { t } = useTranslation()
  const form = useFormContext<TenantPolicyFormValues>()
  const unlimitedBudget = useWatch({
    control: form.control,
    name: 'unlimited_budget',
  })
  const modelNames = useTenantModelNames(props.enabled ?? true)
  const quotaStep = getEditableQuotaStep()
  const currencyLabel = getCurrencyLabel()

  return (
    <>
      <fieldset disabled={props.policyDisabled} className='contents'>
        <SideDrawerSection>
          <h3 className='text-sm font-semibold'>{t('Status and Models')}</h3>
          <FormField
            control={form.control}
            name='status'
            render={({ field }) => (
              <FormItem className={sideDrawerSwitchItemClassName()}>
                <div className='flex flex-col gap-0.5'>
                  <FormLabel className='text-sm'>{t('Enabled')}</FormLabel>
                  <FormDescription className='text-xs'>
                    {t(
                      'Blocked scopes reject API requests attributed to them until enabled again.'
                    )}
                  </FormDescription>
                </div>
                <FormControl>
                  <Switch
                    checked={!!field.value}
                    onCheckedChange={field.onChange}
                    disabled={props.policyDisabled}
                  />
                </FormControl>
              </FormItem>
            )}
          />
          <TenantModelsField
            models={modelNames}
            disabled={props.policyDisabled}
          />
        </SideDrawerSection>

        <SideDrawerSection>
          <h3 className='text-sm font-semibold'>
            {t('Budget and Rate Limits')}
          </h3>
          <FormField
            control={form.control}
            name='unlimited_budget'
            render={({ field }) => (
              <FormItem className={sideDrawerSwitchItemClassName()}>
                <div className='flex flex-col gap-0.5'>
                  <FormLabel className='text-sm'>
                    {t('Unlimited budget')}
                  </FormLabel>
                  <FormDescription className='text-xs'>
                    {t(
                      'Unlimited levels can allocate and consume quota without a top-up.'
                    )}
                  </FormDescription>
                </div>
                <FormControl>
                  <Switch
                    checked={!!field.value}
                    onCheckedChange={field.onChange}
                    disabled={props.policyDisabled}
                  />
                </FormControl>
              </FormItem>
            )}
          />
          {!unlimitedBudget && (
            <FormField
              control={form.control}
              name='max_budget_amount'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('Budget ({{currency}})', { currency: currencyLabel })}
                  </FormLabel>
                  <FormControl>
                    <Input
                      name={field.name}
                      ref={field.ref}
                      onBlur={field.onBlur}
                      value={field.value}
                      type='number'
                      min='0'
                      step={quotaStep}
                      onChange={(event) =>
                        field.onChange(
                          Number.parseFloat(event.target.value) || 0
                        )
                      }
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Budgets share the quota pool; system allocations and top-ups are recorded separately.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}
          <FormField
            control={form.control}
            name='budget_duration'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Budget duration')}</FormLabel>
                <FormControl>
                  <Input {...field} placeholder='30d, 1mo, 24h' />
                </FormControl>
                <FormDescription>
                  {t(
                    'Reset the budget window after this duration. Format: a number followed by mo, w, d, h, m, or s.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className='grid gap-4 sm:grid-cols-2'>
            <FormField
              control={form.control}
              name='rpm_limit'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('RPM limit')}</FormLabel>
                  <FormControl>
                    <Input
                      name={field.name}
                      ref={field.ref}
                      onBlur={field.onBlur}
                      value={field.value}
                      type='number'
                      min='0'
                      step='1'
                      onChange={(event) =>
                        field.onChange(
                          Number.parseInt(event.target.value, 10) || 0
                        )
                      }
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Requests per minute. 0 means unlimited.')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='tpm_limit'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('TPM limit')}</FormLabel>
                  <FormControl>
                    <Input
                      name={field.name}
                      ref={field.ref}
                      onBlur={field.onBlur}
                      value={field.value}
                      type='number'
                      min='0'
                      step='1'
                      onChange={(event) =>
                        field.onChange(
                          Number.parseInt(event.target.value, 10) || 0
                        )
                      }
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Tokens per minute. 0 means unlimited.')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
        </SideDrawerSection>
      </fieldset>

      <SideDrawerSection>
        <h3 className='text-sm font-semibold'>{t('Custom Parameters')}</h3>
        <FormField
          control={form.control}
          name='custom_params'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Custom parameters')}</FormLabel>
              <FormControl>
                <JsonCodeEditor
                  value={field.value || ''}
                  onChange={field.onChange}
                  heightClassName='h-36 min-h-36 max-h-36'
                  ariaLabel={t('Custom parameters')}
                  placeholder='{"key": "value"}'
                />
              </FormControl>
              <FormDescription>
                {t(
                  'Keys returned by the model info endpoints for every model in this scope. Model-specific keys override these keys.'
                )}
              </FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />
        <FormField
          control={form.control}
          name='remark'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Remark')}</FormLabel>
              <FormControl>
                <Textarea
                  {...field}
                  rows={3}
                  className='min-h-20 resize-none'
                  placeholder={t('Optional notes about this scope')}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
      </SideDrawerSection>
    </>
  )
}
