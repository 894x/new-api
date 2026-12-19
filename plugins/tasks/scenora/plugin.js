const RATIOS = ["16:9", "9:16", "4:3", "3:4", "1:1", "21:9"];
const ADAPTIVE = [...RATIOS, "adaptive"];
const RESOLUTIONS = ["480p", "720p", "1080p", "2k", "4k"];
const IMAGE_FIELDS = ["reference_images", "input_reference", "images", "image", "input_images", "image_refs"];

// Grouped model names and direct SKUs from /v1/models. The first resolution
// and ratio are the defaults. The quote is authoritative for media limits.
const families = [
  { id: "happywan", resolutions: ["720p"], duration: [3, 15], ratios: ADAPTIVE },
  { id: "happywan-40s", resolutions: ["480p"], duration: [4, 40], ratios: ADAPTIVE },
  { id: "happywan-a", resolutions: ["720p", "480p", "1080p"], duration: [4, 45], ratios: ADAPTIVE },
  { id: "happywan-prime", resolutions: ["720p", "480p", "1080p"], duration: [4, 45], ratios: ADAPTIVE },
  { id: "pixverse-v7", resolutions: ["720p", "480p", "1080p", "2k"], duration: [4, 60], ratios: [...RATIOS, "3:2", "2:3"] },
  { id: "kling-4.5", resolutions: ["1080p", "720p"], duration: [4, 45], ratios: RATIOS },
  { id: "seedance-2.0-720p", resolutions: ["720p"], duration: [4, 15], ratios: ["9:16"] },
  { id: "seedance-2.5-fast", resolutions: ["720p"], duration: [4, 30], ratios: RATIOS },
  { id: "seedance-2.5-max", resolutions: ["720p", "1080p", "2k", "4k"], duration: [4, 30], ratios: ADAPTIVE },
  { id: "seedance-2.6", resolutions: ["1080p"], duration: [4, 30], ratios: RATIOS },
  { id: "seedance-2.6-flash", resolutions: ["1080p"], duration: [4, 30], ratios: RATIOS },
];
const models = new Map();
for (const family of families) {
  models.set(family.id, family);
  for (const resolution of family.resolutions) {
    if (!family.id.endsWith("-" + resolution)) models.set(family.id + "-" + resolution, { ...family, resolutions: [resolution] });
  }
}
models.set("seedance-2.0-fast-720p", models.get("seedance-2.0-720p"));
models.set("seedance-2.5-max-2160p", models.get("seedance-2.5-max-4k"));

export const meta = {
  apiVersion: 1,
  key: "scenora",
  capabilities: ["video"],
  name: "Scenora",
  version: "1.0.1",
  author: { name: "QuantumNous" },
  description: { en: "Video generation via Scenora", zh: "通过映流生成视频" },
  website: "https://scenora.ink/developers",
  baseUrl: "https://scenora.ink",
  models: Array.from(models.keys()),
  protocols: ["openai_video", "video_generations"],
  fetchMode: "per_task",
  requiredCapabilities: ["scenora-quote@1"],
  usageSchema: {
    credits: { type: "number", unit: "credit", description: { en: "Scenora credit unit price", zh: "映流积分单价" } },
    seconds: { type: "number", unit: "second", description: { en: "Video generation unit price", zh: "视频生成单价" } },
    resolution: { enum: RESOLUTIONS, description: { en: "Output video resolution", zh: "输出视频分辨率" } },
  },
};

function videoSize(request) {
  let { width, height, resolution } = request;
  let ratio = request.ratio ?? request.aspect_ratio;
  const size = request.size;
  if (size != null) {
    if (typeof size !== "string") throw new Error("Invalid video size");
    if (/^\d+x\d+$/i.test(size)) [width, height] = size.toLowerCase().split("x");
    else if (/^\d+[pk]$/i.test(size)) resolution ??= size;
    else ratio ??= size;
  }
  if (width != null || height != null) {
    if (![width, height].every((n) => (typeof n === "string" || typeof n === "number") && Number.isSafeInteger(Number(n)) && Number(n) > 0)) {
      throw new Error("Video width and height must be positive integers");
    }
    const match = [...RATIOS, "3:2", "2:3"].find((value) => {
      const [w, h] = value.split(":");
      return width / height === w / h;
    });
    if (!match || (ratio != null && ratio !== match)) throw new Error("Video dimensions must match a supported aspect ratio");
    ratio = match;
    const shortSide = Math.min(width, height);
    resolution ??= { 480: "480p", 720: "720p", 1080: "1080p", 1440: "2k", 2160: "4k" }[shortSide];
  }
  if (resolution != null) {
    if (typeof resolution !== "string") throw new Error("Invalid video resolution");
    resolution = resolution.toLowerCase();
    if (resolution === "2160p") resolution = "4k";
    if (!RESOLUTIONS.includes(resolution)) throw new Error("Unsupported video resolution");
  }
  return { ratio: ratio === "auto" ? "adaptive" : ratio, resolution };
}

function references(request, fields, limit) {
  const refs = [];
  for (const field of fields) {
    let value = request[field] ?? request[field + "[]"];
    if (value == null) continue;
    if (typeof value === "string" && /^\s*[[{]/.test(value)) value = JSON.parse(value);
    for (const item of Array.isArray(value) ? value : [value]) {
      const url = typeof item === "string" ? item : (item?.url ?? item?.image_url?.url ?? item?.image_url);
      if (typeof url !== "string" || !/^https:\/\/[^/\s?#@\\]+(?:[/?#][^\s\\]*)?$/i.test(url)) {
        throw new Error(fields[0] + " requires public HTTPS URLs");
      }
      refs.push(url);
      if (refs.length > limit) throw new Error("Too many " + fields[0]);
    }
  }
  return refs;
}

function videoRequest(input) {
  if (!input || typeof input !== "object" || Array.isArray(input)) throw new Error("A video request object is required");
  const metadata = typeof input.metadata === "string" ? JSON.parse(input.metadata) : (input.metadata ?? {});
  if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) throw new Error("metadata must be a JSON object");
  const request = { ...metadata, ...input };
  const prompt = typeof request.prompt === "string" ? request.prompt.trim() : "";
  if (!prompt || prompt.length > 40000 || Array.from(prompt).length > 20000) throw new Error("prompt must contain 1 to 20000 characters");
  for (const count of [request.n, request.count]) {
    if (count != null && count !== 1 && count !== "1") throw new Error("Scenora generates one video per request");
  }
  let duration = request.seconds ?? request.duration ?? 5;
  if (typeof duration === "string" && /^\d+$/.test(duration)) duration = Number(duration);
  if (!Number.isInteger(duration) || duration < 3 || duration > 60) throw new Error("Video duration must be an integer between 3 and 60 seconds");
  const body = { prompt, duration, ...videoSize(request) };
  const images = references(request, IMAGE_FIELDS, 50);
  const videos = references(request, ["reference_videos", "videos", "video_reference", "input_videos", "video_refs"], 10);
  const audios = references(request, ["reference_audios", "audios", "audio_references", "input_audios", "audio_refs"], 10);
  if (images.length) body.reference_images = images;
  if (videos.length) body.reference_videos = videos;
  if (audios.length) body.reference_audios = audios;
  if (request.reference_asset_ids != null || request.reference_roles != null) {
    throw new Error("Use reference URLs or uploaded images instead of account-specific Scenora assets");
  }
  if (request.image_mode != null) {
    if (!["first_frame", "first_last_frame", "omni_reference"].includes(request.image_mode)) throw new Error("Unsupported image_mode");
    body.image_mode = request.image_mode;
  }
  return body;
}

function decodeVideoRequest(ctx) {
  const input = ctx.body;
  let request = input.value;
  if (input.kind === "multipart") {
    request = Object.fromEntries(Object.entries(input.fields).map(([name, values]) => [name, values.length === 1 ? values[0] : values]));
  } else if (input.kind !== "json") throw new Error("A JSON object or multipart request is required");
  const body = videoRequest(request);
  const hasMedia = input.files?.length || body.reference_images || body.reference_videos || body.reference_audios;
  return { kind: "submit", model: ctx.model, action: hasMedia ? "image_to_video" : "text_to_video", requestBody: body };
}

export const protocols = {
  openai_video: {
    decodeRequest: decodeVideoRequest,
    render(_ctx, task) {
      if (task.status === "FAILURE") return { error: { code: "video_generation_failed", message: task.fail_reason || "Video generation failed" } };
      return task.data || {};
    },
  },
  video_generations: { decodeRequest: decodeVideoRequest },
};

function videosURL(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "").replace(/\/v1$/, "") + "/v1/videos";
}

export function buildSubmitRequest(ctx) {
  const model = ctx.upstreamModel || ctx.model;
  const body = { model, ...videoRequest(ctx.requestBody) };
  const spec = models.get(model);
  if (ctx.modelMappingResolved !== false) {
    if (!spec) throw new Error("Unsupported Scenora model");
    body.resolution ??= spec.resolutions[0];
    body.ratio ??= spec.ratios[0];
    if (!spec.resolutions.includes(body.resolution)) throw new Error("Unsupported resolution for " + model);
    if (model === "seedance-2.5-max-2160p") body.resolution = "2160p";
    if (!spec.ratios.includes(body.ratio)) throw new Error("Unsupported aspect ratio for " + model);
    const [min, max] = spec.duration;
    if (body.duration < min || body.duration > max) throw new Error(model + " requires a duration of " + min + " to " + max + " seconds");
    for (const file of ctx.files ?? []) {
      if (!IMAGE_FIELDS.includes(file.field.replace(/\[\]$/, ""))) throw new Error("Only reference images can be uploaded as files");
      const images = (body.reference_images ??= []);
      if (images.length >= 50) throw new Error("Too many reference images");
      let mimeType = file.mimeType;
      if (!mimeType || mimeType === "application/octet-stream") {
        const ext = file.filename.split(".").pop().toLowerCase();
        mimeType = "image/" + (ext === "jpg" ? "jpeg" : ext);
      }
      if (!/^image\/(png|jpeg|webp)$/.test(mimeType)) throw new Error("Reference images must be PNG, JPEG or WebP");
      images.push({ __fileRef: file.ref, encoding: "dataUrl", mimeType, maxBytes: 20 * 1024 * 1024 });
    }
  }
  return {
    method: "POST",
    url: videosURL(ctx) + "/generations",
    headers: { Authorization: "Bearer " + ctx.apiKey, "Content-Type": "application/json", "Idempotency-Key": ctx.publicTaskId },
    body,
  };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = ctx.preparedRequestBody;
  // The host freezes the quote for this exact body. Scenora uses 100 units per credit.
  return { credits: body.expected_price_units / 100, seconds: body.duration, resolution: body.resolution === "2160p" ? "4k" : body.resolution };
}

export function parseSubmitError(_ctx, response) {
  const message = response.body?.error?.message;
  return typeof message === "string" && message.trim() ? { message } : null;
}

export function parseSubmitResponse(_ctx, response) {
  const body = response.body;
  if (typeof body?.id !== "string" || !body.id.trim()) throw new Error("Scenora did not return a task ID");
  return { taskId: body.id, taskData: body };
}

export function buildQueryRequest(ctx) {
  return { method: "GET", url: videosURL(ctx) + "/" + encodeURIComponent(ctx.taskId), headers: { Authorization: "Bearer " + ctx.apiKey } };
}

export function parseTaskResult(ctx, body) {
  if (body?.id !== ctx.taskId) return { status: "UNKNOWN" };
  switch (body.status) {
    case "queued":
      return { status: "QUEUED" };
    case "submitting":
      return { status: "SUBMITTED" };
    case "running":
    case "needs_review":
      return { status: "IN_PROGRESS" };
    case "completed":
      return { status: "SUCCESS" };
    case "canceled":
    case "failed":
      return { status: "FAILURE", reason: (typeof body.error === "string" ? body.error : body.error?.message) || "Scenora video generation " + body.status };
    default:
      return { status: "UNKNOWN" };
  }
}

export function sanitizeTaskData(body, publicTaskId) {
  return {
    id: publicTaskId,
    status: body.status,
    seconds: body.duration == null ? undefined : String(body.duration),
    size: body.ratio,
    resolution: body.resolution,
  };
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("Video artifact not found");
  return {
    method: ctx.clientRequest.method,
    url: videosURL(ctx) + "/" + encodeURIComponent(ctx.upstreamTaskId) + "/content?download=1",
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}
