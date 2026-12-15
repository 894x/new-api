# 腾讯 COS 视频中转配置

渠道需要将 Base64 视频转换为临时链接时，可启用私有 COS 桶。默认关闭。普通视频请求不会自动托管原件。

## 部署配置

```dotenv
ASSET_STORAGE_ENABLED=true
COS_BUCKET=your-bucket-1250000000
COS_REGION=ap-guangzhou
COS_SECRET_ID=replace-with-server-secret-id
COS_SECRET_KEY=replace-with-server-secret-key
# 可选：临时凭证 token，必须与上面的 ID/key 配套并按期轮换
COS_SESSION_TOKEN=
# 预签名 GET URL 有效期：60–604800 秒，默认 86400 秒
ASSET_STORAGE_URL_TTL_SECONDS=86400
```

沿用原有环境变量名。密钥仅从部署环境读取。凭证需要对目标桶的 `relay-media/` 前缀拥有上传、读取元数据、下载和删除权限。使用临时凭证时，请确保剩余有效期覆盖签名有效期。

网关保存临时对象的桶、地域和对象键，在签名有效期结束一小时后开始清理。后台每分钟最多处理 100 条过期记录，删除失败后会重试。更换桶或凭证时，保留清理旧临时对象所需的权限。

升级不会删除原素材库的数据库记录、`assets/` 原件或供应商副本。素材库接口和自动清理任务已下线，这些原件仍可能产生存储费用。Seedance 的本地媒体转换和目录容量限制独立于 COS 配置。
