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
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import {
  collectModelNames,
  MODEL_PARAMS_DEFAULT,
  parseJsonObjectValue,
  parseModelCustomParamRows,
  parseModelLimitRows,
  serializeModelCustomParamRows,
  serializeModelLimitRows,
  updateModelConfigRow,
  type ModelConfigRow,
} from '../lib'

export type ModelConfigValue = {
  value: string
  onChange: (value: string) => void
  invalid?: boolean
}

type ModelConfigFieldProps = {
  id?: string
  /** 表格中列出的模型；已配置但不在列表中的模型也会保留在表格中。 */
  models: string[]
  disabled?: boolean
  rpmLimits?: ModelConfigValue
  tpmLimits?: ModelConfigValue
  customParams?: ModelConfigValue
}

function useModelConfigRows(
  field: ModelConfigValue | undefined,
  parse: (raw: string) => ModelConfigRow[],
  serialize: (rows: ModelConfigRow[]) => string
) {
  const value = field?.value ?? ''
  const [rows, setRows] = useState<ModelConfigRow[]>(() => parse(value))
  const [prevValue, setPrevValue] = useState(value)
  const [lastEmitted, setLastEmitted] = useState<string | null>(null)
  let externalChange = false

  // 外部值变化（例如表单重置）时重建行数据；自身 emit 的回显保持当前编辑状态。
  if (value !== prevValue) {
    setPrevValue(value)
    if (value !== lastEmitted) {
      externalChange = true
      setLastEmitted(null)
      setRows(parse(value))
    }
  }

  const emit = (nextRows: ModelConfigRow[]) => {
    setRows(nextRows)
    const nextValue = serialize(nextRows)
    setLastEmitted(nextValue)
    field?.onChange(nextValue)
  }

  return { rows, emit, externalChange }
}

/**
 * 单张表格统一编辑模型的 RPM/TPM 限额与自定义参数：
 * 限额在行内输入框直接编辑，自定义参数通过行内按钮打开 JSON 弹窗。
 */
export function ModelConfigField(props: ModelConfigFieldProps) {
  const { t } = useTranslation()
  const rpmLimits = props.rpmLimits
  const tpmLimits = props.tpmLimits
  const customParams = props.customParams
  const disabled = !!props.disabled
  const rpm = useModelConfigRows(
    rpmLimits,
    parseModelLimitRows,
    serializeModelLimitRows
  )
  const tpm = useModelConfigRows(
    tpmLimits,
    parseModelLimitRows,
    serializeModelLimitRows
  )
  const params = useModelConfigRows(
    customParams,
    parseModelCustomParamRows,
    serializeModelCustomParamRows
  )
  const [editingModel, setEditingModel] = useState<string | null>(null)
  const [draftValue, setDraftValue] = useState(MODEL_PARAMS_DEFAULT)
  const [draftInvalid, setDraftInvalid] = useState(false)

  if (params.externalChange) {
    setEditingModel(null)
    setDraftValue(MODEL_PARAMS_DEFAULT)
    setDraftInvalid(false)
  }

  const modelNames = useMemo(
    () =>
      collectModelNames(props.models, [
        ...rpm.rows,
        ...tpm.rows,
        ...params.rows,
      ]),
    [props.models, rpm.rows, tpm.rows, params.rows]
  )
  const rpmValues = new Map(rpm.rows.map((row) => [row.model, row.value]))
  const tpmValues = new Map(tpm.rows.map((row) => [row.model, row.value]))
  const paramsModels = new Set(params.rows.map((row) => row.model))

  const openParamsDialog = (model: string) => {
    const configured = params.rows.find((row) => row.model === model)
    setEditingModel(model)
    setDraftValue(configured?.value || MODEL_PARAMS_DEFAULT)
    setDraftInvalid(false)
  }

  const closeParamsDialog = () => {
    setEditingModel(null)
    setDraftValue(MODEL_PARAMS_DEFAULT)
    setDraftInvalid(false)
  }

  const saveParams = () => {
    if (!editingModel) return
    const parsed = parseJsonObjectValue(draftValue)
    if (!parsed) {
      setDraftInvalid(true)
      return
    }
    const nextValue = JSON.stringify(parsed, null, 2)
    params.emit(updateModelConfigRow(params.rows, editingModel, nextValue))
    closeParamsDialog()
  }

  const clearParams = () => {
    if (!editingModel) return
    params.emit(updateModelConfigRow(params.rows, editingModel, ''))
    closeParamsDialog()
  }

  const editingConfigured =
    editingModel !== null && paramsModels.has(editingModel)

  const columns: StaticDataTableColumn<string>[] = [
    {
      id: 'model',
      header: t('Model'),
      cell: (model) => <span className='font-medium'>{model}</span>,
    },
  ]

  if (rpmLimits) {
    columns.push({
      id: 'rpm',
      header: t('RPM'),
      className: 'w-24',
      cell: (model) => (
        <Input
          type='number'
          min='0'
          step='1'
          value={rpmValues.get(model) ?? ''}
          placeholder={t('Unlimited')}
          disabled={disabled}
          aria-label={t('RPM limit for {{model}}', { model })}
          aria-invalid={rpmLimits.invalid || undefined}
          className='h-8 w-20 tabular-nums'
          onChange={(event) =>
            rpm.emit(updateModelConfigRow(rpm.rows, model, event.target.value))
          }
        />
      ),
    })
  }

  if (tpmLimits) {
    columns.push({
      id: 'tpm',
      header: t('TPM'),
      className: 'w-24',
      cell: (model) => (
        <Input
          type='number'
          min='0'
          step='1'
          value={tpmValues.get(model) ?? ''}
          placeholder={t('Unlimited')}
          disabled={disabled}
          aria-label={t('TPM limit for {{model}}', { model })}
          aria-invalid={tpmLimits.invalid || undefined}
          className='h-8 w-20 tabular-nums'
          onChange={(event) =>
            tpm.emit(updateModelConfigRow(tpm.rows, model, event.target.value))
          }
        />
      ),
    })
  }

  if (customParams) {
    columns.push({
      id: 'custom-params',
      header: t('Custom parameters'),
      className: 'w-32',
      cell: (model) =>
        paramsModels.has(model) ? (
          <StatusBadge
            label={t('Configured')}
            variant='success'
            copyable={false}
            className='-ml-1.5'
          />
        ) : (
          <StatusBadge
            label={t('Not configured')}
            variant='neutral'
            copyable={false}
            className='-ml-1.5'
          />
        ),
    })
    columns.push({
      id: 'actions',
      header: t('Actions'),
      className: 'w-28 text-right',
      cell: (model) => (
        <div className='flex justify-end'>
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={disabled}
            aria-label={t('Configure {{model}}', { model })}
            onClick={() => openParamsDialog(model)}
          >
            {t('Configure')}
          </Button>
        </div>
      ),
    })
  }

  return (
    <div id={props.id} className='grid gap-2'>
      <div className='max-h-72 overflow-y-auto rounded-md'>
        <StaticDataTable
          tableClassName='table-fixed'
          columns={columns}
          data={modelNames}
          getRowKey={(model) => model}
          emptyContent={t('No models available')}
        />
      </div>
      {customParams ? (
        <Dialog
          open={editingModel !== null}
          onOpenChange={(open) => {
            if (!open) closeParamsDialog()
          }}
          title={t('Custom parameters for {{model}}', {
            model: editingModel ?? '',
          })}
          description={t(
            "This JSON object is merged into the model's info and overrides the scope-level custom parameters."
          )}
          contentClassName='sm:max-w-lg'
          footer={
            <>
              {editingConfigured ? (
                <Button
                  type='button'
                  variant='ghost'
                  className='sm:mr-auto'
                  disabled={disabled}
                  onClick={clearParams}
                >
                  {t('Clear')}
                </Button>
              ) : null}
              <Button
                type='button'
                variant='outline'
                onClick={closeParamsDialog}
              >
                {t('Cancel')}
              </Button>
              <Button type='button' disabled={disabled} onClick={saveParams}>
                {t('Save')}
              </Button>
            </>
          }
        >
          <div className='grid gap-2'>
            <JsonCodeEditor
              value={draftValue}
              onChange={(value) => {
                setDraftValue(value)
                setDraftInvalid(false)
              }}
              ariaLabel={t('Custom parameters for {{model}}', {
                model: editingModel ?? '',
              })}
              placeholder='{"key": "value"}'
              disabled={disabled}
            />
            {draftInvalid ? (
              <p className='text-destructive text-sm' role='alert'>
                {t('Custom params must be a JSON object')}
              </p>
            ) : null}
          </div>
        </Dialog>
      ) : null}
    </div>
  )
}
