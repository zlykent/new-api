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
import { describe, expect, it } from 'vitest'

import { resolveModelProvider } from '../model-provider'

describe('resolveModelProvider', () => {
  it('maps the Cloudflare clef family', () => {
    for (const model of [
      'clef',
      'clef:27b',
      'clef:latest',
      'clef:cloud',
      'clef:27b-cloud',
    ]) {
      expect(resolveModelProvider(model)).toMatchObject({
        name: 'Cloudflare',
        icon: 'Cloudflare.Color',
      })
    }
  })

  it('maps NVIDIA families that do not carry the nvidia prefix', () => {
    for (const model of [
      'nv-embed-v1',
      'nv-rerankqa-mistral-4b-v3',
      'riva-translate-4b-instruct-v2',
      'parakeet-tdt-0.6b-v2',
      'canary-1b-v2',
      'nemoretriever-parse',
    ]) {
      expect(resolveModelProvider(model)).toMatchObject({
        name: 'NVIDIA',
        icon: 'Nvidia.Color',
      })
    }
  })

  it('keeps existing matches', () => {
    expect(resolveModelProvider('deepseek-chat')).toMatchObject({
      name: 'DeepSeek',
    })
    expect(resolveModelProvider('gpt-4o')).toMatchObject({ name: 'OpenAI' })
    expect(resolveModelProvider('glm-5.3')).toMatchObject({ name: 'Zhipu' })
    expect(resolveModelProvider('nvidia/llama-3.3-70b-instruct')).toMatchObject(
      { name: 'NVIDIA' }
    )
  })

  it('maps expanded namespaces and aliases', () => {
    expect(
      resolveModelProvider('@cf/meta/llama-3.1-8b-instruct')
    ).toMatchObject({ name: 'Cloudflare' })
    expect(resolveModelProvider('pplx-70b-online')).toMatchObject({
      name: 'Perplexity',
    })
    expect(resolveModelProvider('sonar')).toMatchObject({ name: 'Perplexity' })
    expect(resolveModelProvider('gpt-neox-20b')).toMatchObject({
      name: 'EleutherAI',
    })
    expect(resolveModelProvider('gpt4')).toMatchObject({ name: 'OpenAI' })
    expect(resolveModelProvider('google/lyria-3')).toMatchObject({
      name: 'Gemini',
    })
    expect(resolveModelProvider('kimi-k2')).toMatchObject({
      name: 'Moonshot',
    })
    expect(resolveModelProvider('speech-02-hd')).toMatchObject({
      name: 'MiniMax',
    })
    expect(resolveModelProvider('step3')).toMatchObject({ name: 'StepFun' })
    expect(resolveModelProvider('bytedance/seed-1.6')).toMatchObject({
      name: 'Doubao',
    })
    expect(resolveModelProvider('seed-2-0')).toMatchObject({ name: 'Doubao' })
    expect(resolveModelProvider('z-ai/glm-4.6')).toMatchObject({
      name: 'Zhipu',
    })
    expect(resolveModelProvider('qianfan/ernie-4.5')).toMatchObject({
      name: 'Baidu',
    })
    expect(resolveModelProvider('lingyiwanwu/yi-large')).toMatchObject({
      name: 'Yi',
    })
    expect(resolveModelProvider('xinghuo-v4')).toMatchObject({
      name: 'iFlytek',
    })
    expect(resolveModelProvider('internvl2-8b')).toMatchObject({
      name: 'InternLM',
    })
    expect(resolveModelProvider('devstral-small')).toMatchObject({
      name: 'Mistral',
    })
    expect(resolveModelProvider('flux-schnell')).toMatchObject({
      name: 'Black Forest Labs',
    })
    expect(resolveModelProvider('wizardlm-2-8x22b')).toMatchObject({
      name: 'Microsoft',
    })
    expect(resolveModelProvider('sd3-medium')).toMatchObject({
      name: 'Stability AI',
    })
    expect(resolveModelProvider('niji-6')).toMatchObject({
      name: 'Midjourney',
    })
    expect(resolveModelProvider('dreamina-3.0')).toMatchObject({
      name: 'Jimeng',
    })
    expect(resolveModelProvider('llama')).toMatchObject({ name: 'Meta' })
  })

  it('maps long-tail provider families', () => {
    const families: [string, string, string][] = [
      ['llava-1.5', 'LLaVA', 'LLaVA.Color'],
      ['MiniCPM-V-2_6', 'OpenBMB', ''],
      ['nomic-embed-text', 'Nomic', ''],
      ['rwkv-6', 'RWKV', 'Rwkv.Color'],
      ['dbrx-instruct', 'Databricks', 'Dbrx.Color'],
      ['kolors-1.0', 'Kolors', 'Kolors.Color'],
      ['ray-2', 'Luma', 'Luma.Color'],
      ['gen4_turbo', 'Runway', 'Runway'],
      ['pika-2.2', 'Pika', 'Pika'],
      ['ideogram-v2', 'Ideogram', 'Ideogram'],
      ['recraft-v3', 'Recraft', 'Recraft'],
      ['eleven_multilingual_v2', 'ElevenLabs', 'ElevenLabs'],
      ['udio-130', 'Udio', 'Udio.Color'],
      ['fish-speech-1.5', 'Fish Audio', 'FishAudio'],
      ['voyage-3', 'Voyage', 'Voyage.Color'],
      ['Ling-flash-2.0', 'Ant Group', 'AntGroup.Color'],
      ['longcat-flash', 'LongCat', 'LongCat.Color'],
      ['SenseNova-V6', 'SenseNova', 'SenseNova.Color'],
      ['skywork-13b', 'Skywork', 'Skywork.Color'],
      ['tiangong-2', 'Tiangong', 'Tiangong.Color'],
      ['pangu-7b', 'Huawei', 'Huawei.Color'],
      ['granite-3.1-8b-instruct', 'IBM', 'IBM'],
      ['exaone-4.0', 'LG', 'LG.Color'],
      ['solar-mini', 'Upstage', 'Upstage.Color'],
      ['arcee/afm-4.5b', 'Arcee', 'Arcee.Color'],
      ['falcon3-7b', 'TII', 'TII.Color'],
      ['pharia-1-llm-7b', 'Aleph Alpha', 'AlephAlpha'],
      ['inflection-3-productivity', 'Inflection', 'Inflection'],
      ['lfm-2.5-1.2b', 'Liquid', 'Liquid'],
      ['reka-flash', 'Reka', 'Reka'],
      ['sakana/fugu', 'Sakana', 'Sakana.Color'],
      ['allenai/OLMo-2-7B', 'Ai2', 'Ai2.Color'],
      ['HuggingFaceTB/SmolLM2-1.7B', 'Hugging Face', 'HuggingFace.Color'],
      ['arctic-embed-m', 'Snowflake', 'Snowflake.Color'],
      ['ltx-video-13b', 'Lightricks', 'Lightricks'],
    ]
    for (const [model, name, icon] of families) {
      expect(resolveModelProvider(model)).toMatchObject({ name, icon })
    }
  })

  it('avoids over-matching similar substrings', () => {
    expect(resolveModelProvider('udio/v1')).toMatchObject({ name: 'Udio' })
    expect(resolveModelProvider('audio-model')).toBeNull()
    expect(resolveModelProvider('dreamstudio-v1')).toBeNull()
    expect(resolveModelProvider('eureka-model')).toBeNull()
    expect(resolveModelProvider('economic-model')).toBeNull()
  })

  it('falls back to the vendor namespace for unknown providers', () => {
    expect(resolveModelProvider('Acme/custom-model')).toEqual({
      name: 'Acme',
      icon: '',
    })
    expect(resolveModelProvider('unknownvendor/qwen3')).toMatchObject({
      name: 'Qwen',
    })
    expect(resolveModelProvider('/custom-model')).toBeNull()
    expect(resolveModelProvider('custom-model')).toBeNull()
  })

  it('returns null for unknown models', () => {
    expect(resolveModelProvider('totally-unknown-model')).toBeNull()
  })
})
