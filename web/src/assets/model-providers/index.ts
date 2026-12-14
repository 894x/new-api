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
import ai21 from './ai21.svg?raw'
import ai360 from './ai360.svg?raw'
import alibabacloud from './alibabacloud.svg?raw'
import anthropic from './anthropic.svg?raw'
import aws from './aws.svg?raw'
import azureai from './azureai.svg?raw'
import baai from './baai.svg?raw'
import baichuan from './baichuan.svg?raw'
import baidu from './baidu.svg?raw'
import bfl from './bfl.svg?raw'
import bytedance from './bytedance.svg?raw'
import claude from './claude.svg?raw'
import cloudflare from './cloudflare.svg?raw'
import cohere from './cohere.svg?raw'
import deepseek from './deepseek.svg?raw'
import doubao from './doubao.svg?raw'
import gemini from './gemini.svg?raw'
import google from './google.svg?raw'
import internlm from './internlm.svg?raw'
import jimeng from './jimeng.svg?raw'
import jina from './jina.svg?raw'
import kimi from './kimi.svg?raw'
import kling from './kling.svg?raw'
import meta from './meta.svg?raw'
import microsoft from './microsoft.svg?raw'
import midjourney from './midjourney.svg?raw'
import minimax from './minimax.svg?raw'
import mistral from './mistral.svg?raw'
import nousresearch from './nousresearch.svg?raw'
import nvidia from './nvidia.svg?raw'
import ollama from './ollama.svg?raw'
import openai from './openai.svg?raw'
import perplexity from './perplexity.svg?raw'
import qwen from './qwen.svg?raw'
import spark from './spark.svg?raw'
import stability from './stability.svg?raw'
import stepfun from './stepfun.svg?raw'
import suno from './suno.svg?raw'
import tencent from './tencent.svg?raw'
import vidu from './vidu.svg?raw'
import wan from './wan.svg?raw'
import xai from './xai.svg?raw'
import xiaomimimo from './xiaomimimo.svg?raw'
import yi from './yi.svg?raw'
import zhipu from './zhipu.svg?raw'

// Only checked-in SVGs may enter this registry. API values select a key, never markup.
export const providerIcons = {
  Ai21: ai21,
  Ai360: ai360,
  AlibabaCloud: alibabacloud,
  Anthropic: anthropic,
  Aws: aws,
  AzureAI: azureai,
  BAAI: baai,
  Baichuan: baichuan,
  Baidu: baidu,
  Bfl: bfl,
  ByteDance: bytedance,
  Claude: claude,
  Cloudflare: cloudflare,
  Cohere: cohere,
  DeepSeek: deepseek,
  Doubao: doubao,
  Gemini: gemini,
  Google: google,
  InternLM: internlm,
  Jimeng: jimeng,
  Jina: jina,
  Kimi: kimi,
  Kling: kling,
  Meta: meta,
  Microsoft: microsoft,
  Midjourney: midjourney,
  Minimax: minimax,
  Mistral: mistral,
  NousResearch: nousresearch,
  Nvidia: nvidia,
  Ollama: ollama,
  OpenAI: openai,
  Perplexity: perplexity,
  Qwen: qwen,
  Spark: spark,
  Stability: stability,
  Stepfun: stepfun,
  Suno: suno,
  Tencent: tencent,
  Vidu: vidu,
  Wan: wan,
  XAI: xai,
  XiaomiMiMo: xiaomimimo,
  Yi: yi,
  Zhipu: zhipu,
  Moonshot: kimi,
  Grok: xai,
  Hunyuan: tencent,
  Wenxin: baidu,
  Volcengine: bytedance,
  ZAI: zhipu,
  Azure: azureai,
}

const byName = new Map(
  Object.entries(providerIcons).map(([key, svg]) => [key.toLowerCase(), svg])
)

export function getProviderSvg(name: string): string | undefined {
  return byName.get(name.toLowerCase())
}
