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
import { useMemo } from 'react'
import { useController, useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection } from '@/components/drawer-layout'

import type { TenantPolicyFormValues } from '../lib'
import { ModelConfigField } from './model-config-field'

type TenantModelConfigSectionProps = {
  models: string[]
  disabled?: boolean
}

/** 组织、团队、项目抽屉共用的模型配置区：同一张表格编辑 RPM/TPM 限额与模型自定义参数。 */
export function TenantModelConfigSection(props: TenantModelConfigSectionProps) {
  const { t } = useTranslation()
  const form = useFormContext<TenantPolicyFormValues>()
  const rpmLimits = useController({
    control: form.control,
    name: 'model_rpm_limits',
  })
  const tpmLimits = useController({
    control: form.control,
    name: 'model_tpm_limits',
  })
  const customParams = useController({
    control: form.control,
    name: 'model_custom_params',
  })
  const selectedModels = useWatch({ control: form.control, name: 'models' })
  // 已分配模型白名单非空时，模型配置表只列出分配给该范围的模型；
  // 空白名单默认全部公共模型分配给该范围，保持展示全部候选。
  const candidateModels = useMemo(() => {
    const selected = Array.isArray(selectedModels)
      ? selectedModels.map((name) => name.trim()).filter(Boolean)
      : []
    if (selected.length === 0) return props.models
    const selectedSet = new Set(selected)
    const known = props.models.filter((name) => selectedSet.has(name))
    const knownSet = new Set(known)
    return [...known, ...selected.filter((name) => !knownSet.has(name))]
  }, [props.models, selectedModels])

  return (
    <SideDrawerSection>
      <div className='grid gap-1'>
        <h3 className='text-sm leading-none font-semibold tracking-tight'>
          {t('Model configuration')}
        </h3>
        <p className='text-muted-foreground text-xs leading-5'>
          {t(
            'Set RPM and TPM limits directly in the table; 0 or empty means unlimited.'
          )}
        </p>
      </div>
      <div className='grid gap-2'>
        <ModelConfigField
          models={candidateModels}
          disabled={props.disabled}
          rpmLimits={{
            value: rpmLimits.field.value || '',
            onChange: rpmLimits.field.onChange,
            invalid: !!rpmLimits.fieldState.error,
          }}
          tpmLimits={{
            value: tpmLimits.field.value || '',
            onChange: tpmLimits.field.onChange,
            invalid: !!tpmLimits.fieldState.error,
          }}
          customParams={{
            value: customParams.field.value || '',
            onChange: customParams.field.onChange,
            invalid: !!customParams.fieldState.error,
          }}
        />
        {rpmLimits.fieldState.error?.message ? (
          <p className='text-destructive text-sm'>
            {t('RPM limit')}: {rpmLimits.fieldState.error.message}
          </p>
        ) : null}
        {tpmLimits.fieldState.error?.message ? (
          <p className='text-destructive text-sm'>
            {t('TPM limit')}: {tpmLimits.fieldState.error.message}
          </p>
        ) : null}
        {customParams.fieldState.error?.message ? (
          <p className='text-destructive text-sm'>
            {t('Custom parameters')}: {customParams.fieldState.error.message}
          </p>
        ) : null}
      </div>
    </SideDrawerSection>
  )
}
