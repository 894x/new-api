# 视频与图片任务插件渠道的 API 示例

以下接口由当前仓库的 `router/channel-router.go` 注册。使用前核实目标版本、管理权限和响应中的 `success`。下面的产品名和汇率仅用于说明配置关系。

## 读取、复制与更新渠道

| 操作 | 接口与要点 |
| --- | --- |
| 查看渠道 | `GET /api/channel/{id}`。检查 `status`、`type`、`models`、`group`、`model_mapping`、`setting` 与 `settings`。状态 `1` 为启用，`2` 为手动停用，`3` 为自动停用。 |
| 复制渠道 | `POST /api/channel/copy/{id}?suffix=...&reset_balance=true`，从成功响应取新 ID。复制会继承源渠道的状态、密钥、设置、模型级覆盖，并创建关联能力。配置期要停用时，可复制已停用且合适的源渠道。源渠道必须继续服务时，可按当前创建接口直接创建手动停用的补充渠道，避免复制出短暂启用的渠道。 |
| 更新渠道 | `PUT /api/channel/`。以最新配置合并指定变更。 `models` 为逗号分隔字符串，`model_mapping`、`setting`、`settings` 是 JSON 字符串。保留无关字段，避免把查询结果中屏蔽的密钥值写回。 |
| 切换状态 | `POST /api/channel/{id}/status`，请求体为 `{"status":2}`（手动停用）或 `{"status":1}`（启用）。编辑渠道的 PUT 不接受 `status`。后台若同时提供修改池内配置的选项，按授权选择。 |
| 查看模型能力 | `GET /api/channel/model-capabilities?model={官方ID}`。可辅助核对各渠道最终上游名、有效参数能力和是否存在配置错误。 |

同一官方 ID 可以出现在不同渠道。示例主渠道的 `model_mapping` 内容为 `{"official-video-v2":"vendor-v2-standard"}`，补充渠道为 `{"official-video-v2":"vendor-v2-premium"}`。同个渠道内一个对外 ID 只能解析为一条映射。避免把多个供应商品写成同一个 JSON 键。

类型 105 的任务插件绑定在 `setting.task_plugin_key`。下例是主渠道 `settings` 内部的 JSON 片段，将它与原有设置合并后再序列化成字符串。两个时长字段对应可能接受的输入形态，实际应用前确认目标入口和插件契约。

```json
{
  "parameter_capabilities": {
    "rules": [
      {
        "selector": {"type": "exact", "value": "vendor-v2-standard"},
        "parameters": {
          "resolution": {"allowed_values": ["480p", "720p"], "on_violation": "reject", "participate_in_selection": true},
          "duration": {"min": 5, "max": 10, "on_violation": "reject", "participate_in_selection": true},
          "seconds": {"min": 5, "max": 10, "on_violation": "reject", "participate_in_selection": true}
        }
      }
    ]
  }
}
```

模型参数能力按映射后的上游 ID 匹配。用补充渠道自己的上游 ID 和能力值配置它，避免复制后还在匹配主渠道产品。如果上游在缺省时采用特定分辨率或时长，额外核对缺省请求的选路与计费结果。只有产品要求显式传参时才设为必填。

## 图片任务渠道

分别核对生成和编辑的入口，例如 `openai_image` 的 `/v1/images/generations` 与 `/v1/images/edits`，再核对选定插件的解码支持。以最终映射的上游模型为匹配对象，限制适用的 `size`、`quality`、`n` 和编辑素材能力。采购价按请求时用 `per_request`，按实际出图张数时用 `per_image` 或插件支持的 `u("image_count")` 表达式。按张计价要核对提交估算和完成时用量。图片渠道用模型级路由与参数能力管理候选渠道。

## 保存并核对采购价

1. 先保存渠道模型与映射。用 `GET /api/channel/{id}/cost-schema?model={官方ID}` 取该渠道的表达式模式和任务用量字段。用 `GET /api/channel/{id}/model-routing-overrides` 读取当前模型行。
2. `PATCH /api/channel/{id}/model-routing-overrides` 接收 `{"overrides":[...]}`。每一行按官方 ID 指定 `model`，保留原行的 `priority_override`、`weight_override` 及需要保留的容量项。显式 `null` 可能清除覆盖。仅更新目标模型行。
3. 固定报价用 `cost_unit_override` 选择 `per_request`、`per_second` 或 `per_image`，用 `cost_price_override` 传 USD 数值。采用相对基准价的折扣方案时才填 `cost_discount_override`。绝对单价和表达式均与折扣互斥。
4. 表达式用成本 Schema 返回的 `task_expr` 或 `tiered_expr`，内容放在 `cost_expression_override`，同时清空固定单价和折扣。任务表达式的结果是整笔 USD，用 `u("requests")`、`u("seconds")` 等本渠道声明且实际提供的用量。不要在任务表达式使用 `fixed()`。
5. 读回各渠道模型行，按原币种复算代表性请求。渠道采购价不会自动生成客户售价。涉及售价时，单独核对共享模型的客户售价是否兼容实际执行插件。

示例按次采购，假设汇率为 1 USD = 8 CNY，报价 ¥4/次，应保存为 0.5 USD/次。下面仅示范目标行之前没有优先级、权重覆盖的情况。

```json
{
  "overrides": [
    {
      "model": "official-video-v2",
      "priority_override": null,
      "weight_override": null,
      "cost_unit_override": "per_request",
      "cost_price_override": 0.5,
      "cost_discount_override": null
    }
  ]
}
```

同一商品若仅支持 480p 和 720p，采购报价分别为 ¥4 和 ¥6.5/次，在同一示例汇率下可写下面的 `task_expr`。仅当两档经渠道能力校验，且传给费用表达式的原始请求中始终有正确的 `resolution` 时，这个两分支写法才合适。有别名、有效缺省值或其他档位时，先确认来源或使用可靠的插件用量字段，再写实际价格分支。

```text
param("resolution") == "480p"
  ? tier("480p", u("requests") * 0.5)
  : tier("720p", u("requests") * 0.8125)
```

## 视频分辨率路由池

按分组、模型和档位读回配置。`preview.inherited: true` 表示沿用上层模型池或默认渠道候选，这属于正常配置。`effective_pool` 的渠道列表为空表示该层显式拒绝该档。只有指定了独立渠道、优先级、权重、调度或禁用策略的档位才需要保存分辨率池。

后台入口和管理接口按路由分组与官方模型 ID 定位。例如 `GET /api/channel/video-routing-pools?routing_group=default&model=official-video-v2`。服务类型范围额外指定 `service_type_id`。用户级覆盖走对应用户路由。变更前读回已有层级、档位和 `revision`，保存时用后端接受的 `{"pools":[...]}`，并保留待编辑档位中的其余渠道和策略值。发生版本冲突时重新加载核对，本来应继承的档位避免保存成空池。`pools` 列的是已保存配置，`effective_pool` 和 `preview.inherited` 体现当前档位是否继承。`preview.candidates` 来自后台合成请求，可用于核对名单，不能代替真实入口、必填字段和插件解码的验证。

## 公开目录与实际支持

`/v1/models` 按请求者可用分组、启用模型、令牌范围和计费条件生成模型列表。公开定价目录按启用模型和可见分组聚合，返回模型和支持的入口类型。两者都没有用于自动同步渠道分辨率白名单的字段。要说明某个档位是否对外支持，查看同一请求范围的有效渠道与参数白名单。比如 720p 专用渠道会被 480p 请求排除；如果该范围的其他启用渠道也无法接 480p，该档请求不可用。模型仍可为 720p 显示在目录里。

## 仓库核对入口

| 主题 | 路径 |
| --- | --- |
| 渠道接口、复制与状态 | `router/channel-router.go`、`controller/channel.go`、`model/channel_model_override.go` |
| 协议匹配、渠道绑定 | `docs/plugin-api/v1.md`、`middleware/task_plugin.go` |
| 模型参数能力与映射 | `model/parameter_capability_selection.go`、`relaykit/dto/parameter_capability.go` |
| 采购表达式、前端货币转换 | `model/channel_cost_expression.go`、`web/src/features/channels/components/upstream-cost-fields.tsx` |
| 视频路由池 | `controller/video_routing_pool.go`、`model/video_routing_pool.go`、`service/video_routing.go` |
| 模型与定价目录 | `controller/model.go`、`relaykit/dto/pricing.go`、`model/pricing.go` |
