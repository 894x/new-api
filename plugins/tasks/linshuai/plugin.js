// Routing names only. Map a routing name to a vendor model, or map each
// vendor display name to its routing name to serve several models per channel.
const VIDEO = "linshuai-video";
const IMAGE = "linshuai-image";

export const meta = {
  apiVersion: 1,
  key: "linshuai",
  capabilities: ["image", "video"],
  name: "Linshuai",
  icon: "text:LS",
  version: "1.0.1",
  author: { name: "QuantumNous" },
  description: { en: "Video and image generation via Linshuai", zh: "通过 Linshuai 生成视频和图片" },
  baseUrl: "https://api.linshuai.cc",
  models: [VIDEO, IMAGE],
  fetchMode: "per_task",
  protocols: [
    { name: "openai_video", models: [VIDEO] },
    { name: "video_generations", models: [VIDEO] },
    { name: "openai_image", models: [IMAGE] },
  ],
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Video generation unit price", zh: "视频生成单价" } },
    requests: { type: "number", unit: "count", unitLabel: { en: "request", zh: "次" }, description: { en: "Video request unit price", zh: "视频请求单价" } },
  },
  usageProfiles: [
    {
      models: [IMAGE],
      schema: {
        image_count: {
          type: "number",
          unit: "count",
          unitLabel: { en: "image", zh: "张" },
          description: { en: "Image generation unit price", zh: "图片生成单价" },
        },
      },
    },
  ],
};

function apiRoot(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "").replace(/\/v1$/, "") + "/v1";
}

function httpsURL(value) {
  return typeof value === "string" && /^https:\/\/[^/\s?#@\\]+(?:[/?#][^\s\\]*)?$/i.test(value);
}

function references(value, field) {
  if (value == null) return [];
  if (typeof value === "string" && value.trim().startsWith("[")) value = JSON.parse(value);
  return (Array.isArray(value) ? value : [value]).map((item) => {
    const url = field === "reference_images" && item?.image_url ? item.image_url : item;
    if (!httpsURL(url)) throw new Error(field + " requires public HTTPS URLs");
    return url;
  });
}

function duration(request) {
  // Send an explicit duration so the reserved seconds always match the request.
  let value = request.seconds ?? request.duration ?? 10;
  if (typeof value === "string" && /^\d+$/.test(value)) value = Number(value);
  if (!Number.isInteger(value) || value < 1 || value > 3600) throw new Error("seconds must be an integer between 1 and 3600");
  return value;
}

function generationBody(request, model, image) {
  if (!request || typeof request.prompt !== "string" || !request.prompt.trim()) throw new Error("prompt is required");
  if (request.n != null && request.n !== 1 && request.n !== "1") throw new Error("Only one result per request is supported");
  const body = { model, prompt: request.prompt };
  let ratio = request.aspect_ratio ?? request.ratio;
  const size = request.size;
  if (!ratio && size && size !== "auto") {
    const dimensions = typeof size === "string" && /^([1-9]\d{0,5})x([1-9]\d{0,5})$/.exec(size);
    if (dimensions) {
      const width = Number(dimensions[1]);
      const height = Number(dimensions[2]);
      let a = width;
      let b = height;
      while (b) [a, b] = [b, a % b];
      ratio = width / a + ":" + height / a;
    } else {
      ratio = size;
    }
  }
  if (ratio != null) {
    if (typeof ratio !== "string" || !/^[1-9]\d*:[1-9]\d*$/.test(ratio)) throw new Error("Invalid aspect ratio");
    body.aspect_ratio = ratio;
  }
  if (image) {
    if (request.image != null || request.mask != null || request.reference_images != null || request.image_urls != null)
      throw new Error("Linshuai only supports text-to-image generation");
    if (request.stream != null && request.stream !== false) throw new Error("Streaming images are not supported");
    if (request.response_format != null && !["url", "b64_json"].includes(request.response_format)) throw new Error("Invalid response_format");
    return body;
  }
  body.seconds = duration(request);
  if (request.resolution != null) {
    if (typeof request.resolution !== "string" || !request.resolution.trim()) throw new Error("Invalid resolution");
    body.resolution = request.resolution.trim();
  }
  const images = references(request.reference_images ?? request.image_urls ?? request.input_reference ?? request.images ?? request.image, "reference_images");
  const videos = references(request.videos ?? request.reference_videos, "videos");
  const audios = references(request.audios ?? request.reference_audios, "audios");
  if (images.length) body.reference_images = images;
  if (videos.length) body.videos = videos;
  if (audios.length) body.audios = audios;
  return body;
}

function decodeRequest(ctx) {
  const image = ctx.protocol === "openai_image";
  if (ctx.operation === "edit") throw new Error("Linshuai does not support image editing");
  let request = ctx.body.value;
  if (!image && ctx.body.kind === "multipart") {
    if (ctx.body.files?.length) throw new Error("Use public HTTPS references instead of uploaded files");
    request = Object.fromEntries(
      Object.entries(ctx.body.fields).map(([name, values]) => [name.replace(/\[\]$/, ""), values.length === 1 ? values[0] : values])
    );
  } else if (ctx.body.kind !== "json") throw new Error("A JSON body is required");
  const body = generationBody(request, ctx.model, image);
  const action = image ? "text_to_image" : body.reference_images || body.videos || body.audios ? "reference_to_video" : "text_to_video";
  return { kind: "submit", model: ctx.model, action, requestBody: body };
}

export const protocols = {
  video_generations: { decodeRequest },
  openai_video: {
    decodeRequest,
    render(_ctx, task) {
      if (task.status === "FAILURE") return { error: { code: "video_generation_failed", message: task.fail_reason || "Video generation failed" } };
      return task.status === "SUCCESS" ? { url: task.result_url } : {};
    },
  },
  openai_image: {
    decodeRequest,
    render(_ctx, task) {
      if (!httpsURL(task.result_url)) throw new Error("Image URL unavailable");
      return { data: [{ url: task.result_url }] };
    },
  },
};

function isImage(ctx) {
  return ctx.model === IMAGE || ctx.upstreamModel === IMAGE || ctx.action === "text_to_image";
}

export function buildSubmitRequest(ctx) {
  if (ctx.files?.length) throw new Error("Only public HTTPS references are supported");
  const image = isImage(ctx);
  const target = ctx.upstreamModel || ctx.model;
  const model = target === VIDEO || target === IMAGE ? ctx.model : target;
  if (ctx.modelMappingResolved && (model === VIDEO || model === IMAGE)) throw new Error("Configure a Linshuai model mapping on the channel");
  if (image && (ctx.model === VIDEO || target === VIDEO)) throw new Error("Invalid Linshuai image model mapping");
  return {
    method: "POST",
    url: apiRoot(ctx) + (image ? "/images/generations" : "/videos/generations"),
    headers: { Authorization: "Bearer " + ctx.apiKey, "Content-Type": "application/json" },
    body: generationBody(ctx.requestBody, model, image),
  };
}

export function extractUsage(ctx) {
  // Legacy per-request prices must not be multiplied by the duration.
  if (ctx.usagePurpose === "billing_ratios") return null;
  return isImage(ctx) ? { image_count: 1 } : { seconds: duration(ctx.requestBody), requests: 1 };
}

export function parseSubmitResponse(_ctx, response) {
  const id = response.body?.task_id;
  if (!Number.isSafeInteger(id) || id <= 0) throw new Error("Linshuai did not return a valid task ID");
  return { taskId: String(id), taskData: response.body };
}

export function buildQueryRequest(ctx) {
  return { method: "GET", url: apiRoot(ctx) + "/tasks/" + encodeURIComponent(ctx.taskId), headers: { Authorization: "Bearer " + ctx.apiKey } };
}

export function parseTaskResult(ctx, body) {
  if (!body || String(body.task_id) !== ctx.taskId || (body.type && body.type !== (isImage(ctx) ? "image" : "video"))) return { status: "UNKNOWN" };
  switch (body.status) {
    case "pending":
      return { status: "QUEUED" };
    case "processing":
      return { status: "IN_PROGRESS" };
    case "failed":
      return {
        status: "FAILURE",
        reason: body.error_message || body.error?.message || (typeof body.error === "string" && body.error) || "Linshuai generation failed",
      };
    case "completed": {
      let url = body.raw_url;
      if (!httpsURL(url)) {
        // download_url points to a signed JSON resolver. Use the configured
        // origin with channel authentication, never a provider-supplied host.
        const request = buildQueryRequest(ctx);
        request.url += "/url";
        const response = utils.fetch(request);
        if (response.status === 202 || response.status === 409) return { status: "IN_PROGRESS" };
        if (response.status !== 200 || String(response.body?.task_id) !== ctx.taskId) return { status: "UNKNOWN" };
        url = response.body.url;
      }
      if (!httpsURL(url)) return { status: "UNKNOWN" };
      return { status: "SUCCESS", url, progress: "100%" };
    }
    default:
      return { status: "UNKNOWN" };
  }
}

export function sanitizeTaskData(body, publicTaskId) {
  return { task_id: publicTaskId, status: body.status, type: body.type, transfer_status: body.transfer_status };
}

export function listArtifacts(task) {
  if (task.status !== "SUCCESS") return [];
  const type = task.data?.type || (task.action === "text_to_image" ? "image" : "video");
  return [{ key: type, type }];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== listArtifacts(ctx)[0]?.key || !httpsURL(ctx.resultUrl)) throw new Error("Artifact unavailable");
  return { url: ctx.resultUrl, method: ctx.clientRequest.method, credentialless: true };
}
