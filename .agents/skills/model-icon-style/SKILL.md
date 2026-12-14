---
name: model-icon-style
description: 在 new-api 前端新增、重绘或审查模型、厂商、Agent 工具和界面 icon 时使用。模型品牌沿用 Agent 工具配置侧栏的深蓝描边、柔彩填充与小表情，导航与操作沿用 Studio 手绘图标。
---

# 模型与界面图标

## 模型、厂商与 Agent 工具

先对照 `web/src/features/model-docs/components/agent-icon.tsx` 的 Codex、Claude Code、Gemini CLI，再看 `web/src/assets/model-providers/` 中的 `gemini.svg`、`deepseek.svg`、`openai.svg` 和 `kimi.svg`。同一品牌的模型与工具可以有各自的轮廓，放在同一行时应有相近的视觉重量。

- 在 24×24 画布上画出最容易识别的轮廓，主体约占 18–21 个单位，给描边留出边距。用轻微弧度和不完全对称的转角保留手绘感。保留品牌特征，如鲸尾、六瓣结、字母缺口和四角星。
- 使用 `stroke="#26334a"`、`stroke-width="1.55"`、`stroke-linecap="round"` 和 `stroke-linejoin="round"`。主色选接近品牌的浅蓝 `#a3c2ff`、杏橙 `#ffb18a`、淡紫 `#bfadff`、薄荷绿 `#8adeb7` 等实色，辅色用于局部区分。避免黑白剪影、渐变、统一底板和大面积光效。
- 在轮廓内有足够空间时，用一对约 1 单位长的短竖线画眼睛，可加一条浅弧微笑或小星芒。密集图形先保留负空间，避免强塞五官。16px 下眼睛、嘴和外轮廓不能粘连。
- 模型图标的暗色浅边统一由 `getLobeIcon` 渲染层提供 `dark:drop-shadow-[0_0_0.8px_#fff]`，SVG 内不嵌滤镜。Agent 工具沿用 `AgentIcon` 的公共外壳。

## 接入模型图标

1. 先查 `web/src/assets/model-providers/index.ts` 和 `web/src/lib/model-provider.ts`。已有同一图形的品牌名或旧键时复用映射，如 Moonshot 对应 Kimi。检查实际模型 ID、厂商键及 `.Color`。不要为一个模型的不同版本重复画图。
2. 先查可用的 `llm-test-web/frontend/src/assets/model-providers/`，复用品牌造型并按上述规则调整线条、填色与表情。缺失品牌按同一标准补绘。保留许可，在 `sources.json` 中用 `adapted` 和 `redrawn` 区分来源。构建只依赖仓库内文件。
3. 根节点使用 `viewBox="0 0 24 24"`、`fill="none"` 和上述描边，宽高均为 `1em`，保留品牌 `title`。在各路径上指定填色。
4. 在本地目录以小写文件名保存 SVG，并在注册表静态导入。只允许自包含的矢量图形。禁用位图、外链、脚本、事件、`foreignObject`、全局 ID 和 `url(...)`。接口数据只能选键，不能提供内联标记或拼接路径。
5. 模型行、卡片和详情使用 `getModelIcon`，依次采用模型配置、厂商配置、模型名推断，未知项保持该界面原有降级。已有图标键的入口使用 `getLobeIcon`，保留自定义图标、特殊变体和链式参数。新增识别规则时检查渠道分组与日志标签，避免宽泛子串抢先匹配。

## 导航和操作

从 `@/components/icons` 复用。确需新增时，参考 `web/src/components/icons/actions.tsx`，用 `StudioSvg` 透传属性，保留 24×24 画布、1.75 默认线宽、圆端圆角和略有弧度的手绘线条。用 `STUDIO_TINT` 加一处浅色填充，开放路径可用 `PUDDLE_SM`。不要在业务页面另起一套图标库。

## 验收

- 在浅色和深蓝背景并排检查 16px、20px 和卡片实际尺寸。对照 Agent 侧栏检查五官、负空间、裁切、重复渲染和对齐。邻近文字已说明含义时隐藏装饰图标，纯图标按钮保留可访问名称。
- 在 `web/` 运行 `bun run test src/lib/__tests__/lobe-icon.test.tsx src/features/usage-logs/components/__tests__/model-badge.test.tsx src/features/pricing/__tests__/model-cards.test.tsx`。界面图标运行 `bun run test src/components/icons/__tests__/studio-icons.test.tsx`。按 `web/AGENTS.md` 补充受影响页面测试、类型检查与 lint。
