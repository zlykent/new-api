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

type ModelProvider = {
  readonly name: string
  readonly icon: string
  readonly label?: string
}

type ModelProviderRule = ModelProvider & {
  keywords?: readonly string[]
  pattern?: RegExp
  fallbackKeywords?: readonly string[]
  fallbackPattern?: RegExp
}

// Match specific providers before overlapping model families: 360gpt before
// GPT, and Perplexity's Sonar / NVIDIA's Nemotron before Llama or Mixtral.
const MODEL_PROVIDER_RULES: readonly ModelProviderRule[] = [
  { name: '360 AI', icon: 'Ai360.Color', keywords: ['360gpt', '360zhinao', '360ai'] },
  {
    name: 'Perplexity',
    icon: 'Perplexity.Color',
    keywords: ['perplexity', 'sonar-', 'pplx', 'r1-1776'],
    pattern: /(?:^|[/.:])sonar(?:$|[-_./:])/,
  },
  {
    name: 'NVIDIA',
    icon: 'Nvidia.Color',
    keywords: [
      'nvidia',
      'nemotron',
      'nv-embed',
      'nv-rerank',
      'riva-',
      'parakeet-',
      'canary-',
      'nemoretriever',
      'cosmos-',
    ],
  },
  {
    name: 'Cloudflare',
    icon: 'Cloudflare.Color',
    keywords: ['clef', '@cf/', 'cloudflare', 'workers-ai'],
  },
  {
    name: 'EleutherAI',
    icon: '',
    keywords: ['eleutherai', 'eleuther-ai', 'pythia', 'gpt-neox', 'gpt-j'],
  },
  {
    name: 'OpenAI',
    icon: 'OpenAI.Color',
    fallbackKeywords: [
      'text-embedding-',
      'omni-moderation',
      'dall-e',
      'whisper',
      'tts-',
    ],
    fallbackPattern: /\bo[134](?:-|$)/,
    keywords: [
      'openai',
      'gpt-',
      'gpt3',
      'gpt4',
      'gpt5',
      'chatgpt',
      'codex',
      'dall-e-',
      'whisper-',
      'omni-moderation-',
      'text-moderation-',
      'text-embedding-ada-',
      'text-embedding-3-',
      'text-ada-',
      'text-babbage-',
      'text-curie-',
      'davinci-',
      'babbage-',
      'computer-use-preview',
      'sora',
    ],
    pattern: /(?:^|[/.:])(?:o(?:1|3|4)(?=$|[-.:])|tts-)/,
  },
  {
    name: 'Anthropic',
    icon: 'Claude.Color',
    label: 'Claude',
    keywords: ['anthropic', 'claude'],
  },
  {
    name: 'Gemini',
    icon: 'Gemini.Color',
    keywords: [
      'gemini',
      'gemma',
      'learnlm',
      'imagen',
      'veo',
      'nano-banana',
      'palm-',
      'lyria',
      'google',
      'bison',
      'code-gecko',
      'text-unicorn',
    ],
    pattern: /(?:^|[/.:])aqa$/,
  },
  {
    name: 'xAI',
    icon: 'Grok.Color',
    label: 'Grok',
    keywords: ['x-ai', 'xai', 'grok'],
  },
  { name: 'DeepSeek', icon: 'DeepSeek.Color', keywords: ['deepseek'] },
  {
    name: 'Qwen',
    icon: 'Qwen.Color',
    keywords: ['qwen', 'qwq', 'qvq', 'tongyi', 'gte-'],
    pattern: /(?:^|[/.:])(?:text-embedding-v\d+|gui-plus|z-image)(?:$|[-_.:])/,
  },
  { name: 'Wan', icon: 'Wan', pattern: /(?:^|[/.:])wan(?:x?\d|[-_])/ },
  { name: 'Moonshot', icon: 'Moonshot.Color', keywords: ['moonshot', 'kimi'] },
  {
    name: 'MiniMax',
    icon: 'Minimax.Color',
    keywords: ['minimax', 'abab', 'hailuo', 'speech-0', 'speech-2'],
    pattern: /^(?:t2v|i2v|s2v)-01(?:-|$)/,
  },
  {
    name: 'Doubao',
    icon: 'Doubao.Color',
    keywords: [
      'doubao',
      'volcengine',
      'bytedance',
      'byte-dance',
      'seedance',
      'seedream',
      'seed-oss',
      'skylark',
    ],
    pattern: /(?:^|[/.:])seed-\d/,
  },
  {
    name: 'Zhipu',
    icon: 'Zhipu.Color',
    fallbackKeywords: ['glm-'],
    keywords: [
      'zhipu',
      'zai-org',
      'zai/',
      'z-ai/',
      'z.ai/',
      'thudm',
      'chatglm',
      'cogview',
      'cogvideo',
      'cogagent',
      'codegeex',
    ],
    pattern: /(?:^|[/._-])glm(?=$|[-._])/,
  },
  {
    name: 'Baidu',
    icon: 'Wenxin.Color',
    keywords: ['baidu', 'wenxin', 'ernie', 'qianfan'],
  },
  {
    name: 'Yi',
    icon: 'Yi.Color',
    fallbackKeywords: ['yi-'],
    keywords: ['01-ai', 'lingyiwanwu', 'zeroone'],
    pattern: /(?:^|[/.:])yi(?=$|[-_])/,
  },
  {
    name: 'iFlytek',
    icon: 'Spark.Color',
    label: 'iFlyTek',
    fallbackKeywords: ['spark'],
    keywords: ['iflytek', 'sparkdesk', 'xinghuo', 'xfyun'],
  },
  {
    name: 'Tencent',
    icon: 'Hunyuan.Color',
    keywords: ['tencent', 'hunyuan'],
    pattern: /(?:^|[/.:])hy\d*(?=$|[-_.:])/,
  },
  { name: 'Baichuan', icon: 'Baichuan.Color', keywords: ['baichuan'] },
  {
    name: 'InternLM',
    icon: 'InternLM.Color',
    keywords: ['internlm', 'internvl'],
    pattern: /(?:^|[/.:])intern-s\d/,
  },
  {
    name: 'StepFun',
    icon: 'Stepfun.Color',
    keywords: ['stepfun', 'step-'],
    pattern: /(?:^|[/.:])step\d/,
  },
  {
    name: 'MiMo',
    icon: 'XiaomiMiMo',
    keywords: ['xiaomi', 'mimo-'],
    pattern: /(?:^|[/.:])mimo(?:$|[-_./:])/,
  },
  {
    name: 'Mistral',
    icon: 'Mistral.Color',
    keywords: [
      'mistral',
      'mixtral',
      'codestral',
      'devstral',
      'ministral',
      'pixtral',
      'voxtral',
      'magistral',
    ],
  },
  {
    name: 'Meta',
    icon: 'Meta.Color',
    fallbackKeywords: ['meta-'],
    keywords: ['meta-llama', 'meta/', 'facebook/', 'muse-', 'llama'],
  },
  {
    name: 'Cohere',
    icon: 'Cohere.Color',
    keywords: ['cohere', 'command-', 'c4ai-', 'aya-'],
    pattern: /(?:^|[/.:])command(?:$|[-_./:])/,
  },
  {
    name: 'Jina',
    icon: 'Jina',
    keywords: ['jinaai', 'jina-'],
    pattern: /(?:^|[/.:])jina(?:$|[-_./:])/,
  },
  {
    name: 'BAAI',
    icon: 'BAAI',
    keywords: ['baai', 'bge-'],
    pattern: /(?:^|[/.:])bge(?:$|[-_./:])/,
  },
  {
    name: 'Black Forest Labs',
    icon: 'Bfl',
    keywords: ['black-forest-labs', 'flux'],
  },
  {
    name: 'Microsoft',
    icon: 'Microsoft.Color',
    keywords: ['microsoft', 'wizardlm', 'wizardcoder'],
    pattern: /(?:^|[/.:])phi(?=$|[-._])/,
  },
  {
    name: 'SenseNova',
    icon: 'SenseNova.Color',
    keywords: [
      'sensenova',
      'sense-nova',
      'sensetime',
      'sense-time',
      'sensechat',
      'sense-chat',
    ],
  },
  {
    name: 'Amazon',
    icon: 'Aws.Color',
    keywords: ['amazon', 'nova-', 'titan-'],
  },
  { name: 'AI21 Labs', icon: 'Ai21', keywords: ['ai21', 'jamba'] },
  {
    name: 'Stability AI',
    icon: 'Stability.Color',
    keywords: ['stability', 'stable-', 'stablelm', 'sdxl', 'sd3'],
  },
  {
    name: 'Nous Research',
    icon: 'NousResearch',
    keywords: ['nousresearch', 'hermes-'],
    pattern: /(?:^|[/.:])(?:nous|hermes)(?:$|[-_./:])/,
  },
  {
    name: 'Midjourney',
    icon: 'Midjourney',
    keywords: ['midjourney', 'niji', 'mj_', 'mj-', 'swap_face'],
  },
  { name: 'Kling', icon: 'Kling.Color', keywords: ['kling', 'keling'] },
  { name: 'Vidu', icon: 'Vidu.Color', keywords: ['vidu'] },
  { name: 'Suno', icon: 'Suno', keywords: ['suno'] },
  { name: 'Jimeng', icon: 'Jimeng.Color', keywords: ['jimeng', 'dreamina'] },
  // Long-tail providers and media generation families.
  { name: 'LLaVA', icon: 'LLaVA.Color', keywords: ['llava'] },
  {
    name: 'OpenBMB',
    icon: '',
    keywords: ['openbmb', 'minicpm', 'omnilmm', 'voxcpm'],
  },
  {
    name: 'Nomic',
    icon: '',
    keywords: ['nomic-ai', 'nomic/'],
    pattern: /(?:^|[/.:])nomic(?:$|[-_./:])/,
  },
  { name: 'RWKV', icon: 'Rwkv.Color', keywords: ['rwkv'] },
  { name: 'Databricks', icon: 'Dbrx.Color', keywords: ['dbrx', 'databricks'] },
  { name: 'Kolors', icon: 'Kolors.Color', keywords: ['kolors'] },
  {
    name: 'Luma',
    icon: 'Luma.Color',
    keywords: ['dream-machine', 'dreammachine'],
    pattern:
      /(?:^|[/.:])(?:luma(?:$|[-_./:])|ray-(?:flash|video|\d)|photon-\d)/,
  },
  {
    name: 'Runway',
    icon: 'Runway',
    keywords: ['runway'],
    pattern: /(?:^|[/.:])(?:gen-?[34]|act-(?:one|two))/,
  },
  { name: 'Pika', icon: 'Pika', keywords: ['pika'] },
  { name: 'Ideogram', icon: 'Ideogram', keywords: ['ideogram'] },
  { name: 'Recraft', icon: 'Recraft', keywords: ['recraft'] },
  {
    name: 'ElevenLabs',
    icon: 'ElevenLabs',
    keywords: ['elevenlabs', 'eleven-labs', 'eleven_'],
    pattern: /(?:^|[/.:])eleven(?:$|[-_./:])/,
  },
  { name: 'Udio', icon: 'Udio.Color', pattern: /(?:^|[/.:])udio(?:$|[-_./:])/ },
  {
    name: 'Fish Audio',
    icon: 'FishAudio',
    keywords: ['fish-audio', 'fish_audio', 'fishaudio', 'fish-speech'],
  },
  { name: 'Voyage', icon: 'Voyage.Color', keywords: ['voyage'] },
  {
    name: 'Ant Group',
    icon: 'AntGroup.Color',
    keywords: ['inclusionai', 'inclusion-ai', 'antgroup', 'ant-group'],
    pattern: /(?:^|[/.:])(?:ling|ring)(?:$|[-_./:])/,
  },
  {
    name: 'LongCat',
    icon: 'LongCat.Color',
    keywords: ['longcat', 'long-cat', 'meituan'],
  },
  { name: 'Skywork', icon: 'Skywork.Color', keywords: ['skywork', 'kunlun'] },
  { name: 'Tiangong', icon: 'Tiangong.Color', keywords: ['tiangong'] },
  {
    name: 'Huawei',
    icon: 'Huawei.Color',
    keywords: ['huawei', 'pangu', 'openpangu'],
  },
  {
    name: 'IBM',
    icon: 'IBM',
    keywords: ['ibm/', 'ibm-', 'granite-'],
    pattern: /(?:^|[/.:])granite(?:$|[-_./:])/,
  },
  {
    name: 'LG',
    icon: 'LG.Color',
    keywords: ['exaone', 'lgai', 'lg-ai', 'lg/'],
  },
  {
    name: 'Upstage',
    icon: 'Upstage.Color',
    keywords: ['upstage', 'solar-'],
    pattern: /(?:^|[/.:])solar(?:$|[-_./:])/,
  },
  { name: 'Arcee', icon: 'Arcee.Color', keywords: ['arcee'] },
  {
    name: 'TII',
    icon: 'TII.Color',
    keywords: ['tiiuae', 'tii/'],
    pattern: /(?:^|[/.:])falcon(?=$|[-_./:\d])/,
  },
  {
    name: 'Aleph Alpha',
    icon: 'AlephAlpha',
    keywords: ['aleph-alpha', 'alephalpha', 'pharia-', 'luminous-'],
  },
  { name: 'Inflection', icon: 'Inflection', keywords: ['inflection'] },
  {
    name: 'Liquid',
    icon: 'Liquid',
    keywords: ['liquid', 'lfm-'],
    pattern: /(?:^|[/.:])lfm\d?(?:$|[-_./:])/,
  },
  {
    name: 'Reka',
    icon: 'Reka',
    keywords: ['rekavision'],
    pattern: /(?:^|[/.:])reka(?:$|[-_./:])/,
  },
  { name: 'Sakana', icon: 'Sakana.Color', keywords: ['sakana'] },
  {
    name: 'Ai2',
    icon: 'Ai2.Color',
    keywords: ['allenai', 'allen-ai', 'olmo', 'molmo', 'tulu', 'tülu'],
  },
  {
    name: 'Hugging Face',
    icon: 'HuggingFace.Color',
    keywords: ['huggingface', 'hugging-face', 'smollm', 'smolvlm', 'zephyr-'],
  },
  {
    name: 'Snowflake',
    icon: 'Snowflake.Color',
    keywords: ['snowflake', 'arctic-embed'],
  },
  {
    name: 'Lightricks',
    icon: 'Lightricks',
    keywords: ['lightricks', 'ltx-video', 'ltx-'],
  },
]

export function resolveModelProvider(modelName: string): ModelProvider | null {
  const trimmed = modelName.trim()
  const model = trimmed.toLowerCase()

  // The broader log aliases are fallbacks so text-embedding-v3 stays Qwen
  // and step-tts-mini stays StepFun instead of matching OpenAI first.
  const matched =
    MODEL_PROVIDER_RULES.find(
      (rule) =>
        rule.keywords?.some((keyword) => model.includes(keyword)) ||
        rule.pattern?.test(model)
    ) ??
    MODEL_PROVIDER_RULES.find(
      (rule) =>
        rule.fallbackKeywords?.some((keyword) => model.includes(keyword)) ||
        rule.fallbackPattern?.test(model)
    )

  if (matched) return matched

  // Unknown vendor namespaces still keep their own group instead of falling
  // into "Other": vendor/model maps to the vendor prefix with no icon.
  const slashIndex = trimmed.indexOf('/')
  if (slashIndex > 0) {
    return { name: trimmed.slice(0, slashIndex), icon: '' }
  }

  return null
}
