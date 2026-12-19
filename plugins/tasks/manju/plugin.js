const RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const IMAGE_FIELDS = ["reference_images", "image_refs", "input_reference", "images", "image", "input_images"];
const MAX_IMAGE_BYTES = 15 * 1024 * 1024;

export const meta = {
  apiVersion: 1,
  key: "manju",
  capabilities: ["video"],
  name: "Manju",
  icon: "text:MJ",
  version: "1.0.1",
  author: { name: "QuantumNous" },
  description: { en: "Seedance 2.5 video generation via Manju", zh: "通过 Manju 生成 Seedance 2.5 视频" },
  website: "https://manju.my/docs/#m-seedance-2-5",
  baseUrl: "https://manju.my",
  models: ["seedance-2.5"],
  fetchMode: "per_task",
  protocols: ["openai_video", "video_generations"],
  requiredCapabilities: ["artifact-refresh@1"],
  usageSchema: {
    video_count: {
      type: "number",
      unit: "count",
      unitLabel: { en: "video", zh: "条" },
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
  },
};

function aspectRatio(request) {
  const ratio = request.ratio ?? request.aspect_ratio;
  if (ratio != null) {
    if (!RATIOS.includes(ratio)) throw new Error("Unsupported aspect ratio");
    return ratio;
  }
  let { size, width, height } = request;
  if (size == null && width == null && height == null) return "16:9";
  if (RATIOS.includes(size)) return size;
  if (size != null) {
    if (typeof size !== "string" || !/^\d+x\d+$/.test(size)) throw new Error("Invalid video size");
    [width, height] = size.split("x");
  }
  if (![width, height].every((v) => (typeof v === "number" || typeof v === "string") && Number.isSafeInteger(Number(v)) && Number(v) > 0)) {
    throw new Error("width and height must be positive integers");
  }
  const match = RATIOS.find((value) => {
    const [w, h] = value.split(":");
    return width / height === w / h;
  });
  if (!match) throw new Error("Video dimensions must match a supported aspect ratio");
  return match;
}

function references(request, fields, limit, multipart, allowInline = false) {
  const refs = [];
  for (const name of fields) {
    const value = request[name] ?? request[name + "[]"];
    if (value == null) continue;
    const items = multipart && typeof value === "string" && /^\s*[[{]/.test(value) ? JSON.parse(value) : value;
    for (const item of Array.isArray(items) ? items : [items]) {
      let source = item;
      if (name === "input_reference" && item && typeof item === "object") {
        if (item.file_id != null) throw new Error("Manju requires an image_url or an uploaded image instead of file_id");
        source = item.image_url;
      }
      const ref = typeof source === "string" ? source.trim() : "";
      const inline = allowInline && /^data:image\/[\w.+-]+;base64,/i.test(ref);
      if (!inline && !/^https?:\/\/[^/\s?#@]+(?:[/?#][^\s]*)?$/i.test(ref)) {
        throw new Error("Invalid reference in " + name);
      }
      if (inline && ref.length - ref.indexOf(",") - 1 > MAX_IMAGE_BYTES * 4 / 3) throw new Error("Reference images must not exceed 15 MB");
      refs.push(ref);
      if (refs.length > limit) throw new Error("Too many references in " + fields[0]);
    }
  }
  return refs;
}

function videoRequest(request, model, multipart = false) {
  const metadata = typeof request.metadata === "string" ? JSON.parse(request.metadata) : request.metadata;
  if (metadata != null) {
    if (typeof metadata !== "object" || Array.isArray(metadata)) throw new Error("metadata must be a JSON object");
    const encoded = JSON.stringify(metadata);
    if (encoded.length > 2048 || encoded.includes('"__fileRef":') || encodeURIComponent(encoded).replace(/%../g, "x").length > 2048) {
      throw new Error("metadata must be at most 2048 bytes and cannot contain file placeholders");
    }
  }
  const prompt = typeof request.prompt === "string" ? request.prompt.trim() : "";
  const length = prompt.length > 8000 ? prompt.length : Array.from(prompt).length;
  if (length < 5 || length > 4000) throw new Error("prompt must contain 5 to 4000 characters");
  if (request.callback_url != null) throw new Error("Manju does not support callback_url");
  if (request.n != null && request.n !== 1 && request.n !== "1") throw new Error("Manju generates one video per request");
  let seconds = request.seconds ?? request.duration ?? 5;
  if (typeof seconds === "string" && /^\d+$/.test(seconds)) seconds = Number(seconds);
  if (!Number.isInteger(seconds) || seconds < 4 || seconds > 30) throw new Error("seconds must be an integer between 4 and 30");
  if (request.resolution != null && request.resolution !== "720p") throw new Error("Manju Seedance 2.5 supports 720p");
  const body = { model, prompt, seconds, ratio: aspectRatio(request), resolution: "720p" };
  if (metadata != null) body.metadata = metadata;
  const images = references(request, IMAGE_FIELDS, 30, multipart, true);
  const videos = references(request, ["reference_videos", "video_refs", "input_videos", "video_reference"], 10, multipart);
  const audios = references(request, ["reference_audios", "audio_refs", "input_audios", "audio_references"], 10, multipart);
  if (images.length) body.reference_images = images;
  if (videos.length) body.reference_videos = videos;
  if (audios.length) body.reference_audios = audios;
  return body;
}

function decodeVideoRequest(ctx) {
  const input = ctx.body;
  const multipart = input.kind === "multipart";
  let request = input.value;
  if (multipart) {
    request = Object.fromEntries(Object.entries(input.fields).map(([k, values]) => [k, values.length === 1 ? values[0] : values]));
  } else if (input.kind !== "json" || !request || typeof request !== "object" || Array.isArray(request)) {
    throw new Error("A JSON object or multipart request is required");
  }
  const body = videoRequest(request, ctx.model, multipart);
  const hasMedia = input.files?.length || body.reference_images || body.reference_videos || body.reference_audios;
  const action = hasMedia ? "image_to_video" : "text_to_video";
  return { kind: "submit", model: ctx.model, action, requestBody: body };
}

export const protocols = {
  openai_video: {
    decodeRequest: decodeVideoRequest,
    render(_ctx, task) {
      if (task.status === "FAILURE") return { error: { code: "video_generation_failed", message: "Video generation failed" } };
      return task.data || {};
    },
  },
  video_generations: { decodeRequest: decodeVideoRequest },
};

function videosURL(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "") + "/v1/videos";
}

export function buildSubmitRequest(ctx) {
  // Generic task submissions can reach the driver without a protocol decoder.
  const body = videoRequest(ctx.requestBody, ctx.upstreamModel || ctx.model);
  for (const file of ctx.files || []) {
    if (!IMAGE_FIELDS.includes(file.field.replace(/\[\]$/, ""))) throw new Error("Only reference images can be uploaded as files");
    if (!body.reference_images) body.reference_images = [];
    if (file.size > MAX_IMAGE_BYTES || body.reference_images.length >= 30) {
      throw new Error("At most 30 reference images of up to 15 MB each are allowed");
    }
    let mimeType = file.mimeType;
    if (!mimeType || mimeType === "application/octet-stream") {
      const ext = file.filename.split(".").pop().toLowerCase();
      mimeType = "image/" + (ext === "jpg" ? "jpeg" : ext);
    }
    if (!/^image\/(png|jpeg|webp)$/.test(mimeType)) throw new Error("Reference images must be PNG, JPEG or WebP");
    body.reference_images.push({ __fileRef: file.ref, encoding: "dataUrl", mimeType, maxBytes: MAX_IMAGE_BYTES });
  }
  return {
    method: "POST",
    url: videosURL(ctx),
    headers: { Authorization: "Bearer " + ctx.apiKey, "Content-Type": "application/json" },
    body,
  };
}

export function extractUsage() {
  return { video_count: 1 };
}

export function parseSubmitError(_ctx, response) {
  const error = response.body?.error ?? response.body;
  if (typeof error?.message !== "string" || !error.message.trim()) return null;
  return { code: typeof error.code === "string" ? error.code : undefined, message: error.message };
}

export function parseSubmitResponse(ctx, response) {
  const data = response.body;
  if (typeof data?.id !== "string" || !data.id.trim()) {
    const error = parseSubmitError(ctx, response);
    if (error) return { error };
    throw new Error("Manju did not return a video task ID");
  }
  return { taskId: data.id, taskData: data };
}

export function buildQueryRequest(ctx) {
  return {
    method: "GET",
    url: videosURL(ctx) + "/" + encodeURIComponent(ctx.taskId),
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

export function parseTaskResult(ctx, body) {
  if (body?.id && body.id !== ctx.taskId) return { status: "UNKNOWN" };
  switch (body?.status) {
    case "queued":
    case "in_progress": {
      const status = body.status === "queued" ? "QUEUED" : "IN_PROGRESS";
      const progress = body.progress;
      if (Number.isFinite(progress) && progress >= 0 && progress < 100) return { status, progress: progress + "%" };
      return { status };
    }
    case "failed":
      return { status: "FAILURE", reason: body.error?.message || "Manju video generation failed" };
    case "completed":
      if (typeof body.url !== "string" || !/^https?:\/\/\S+$/i.test(body.url)) return { status: "UNKNOWN" };
      return { status: "SUCCESS", state: { url: body.url, poster_url: body.poster_url } };
    default:
      return { status: "UNKNOWN" };
  }
}

export function sanitizeTaskData(body, publicTaskId) {
  const data = { id: publicTaskId, status: body.status, progress: body.progress };
  if (body.metadata != null) data.metadata = body.metadata;
  return data;
}

export function listArtifacts(task) {
  if (task.status !== "SUCCESS") return [];
  const artifacts = [{ key: "video", type: "video" }];
  if (task.state?.poster_url) artifacts.push({ key: "poster", type: "image" });
  return artifacts;
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video" && ctx.artifactKey !== "poster") throw new Error("Artifact not found");
  const fresh = ctx.refreshedData;
  if (fresh && (fresh.id !== ctx.upstreamTaskId || fresh.status !== "completed")) throw new Error("Invalid Manju task refresh");
  const url = (fresh || ctx.state)?.[ctx.artifactKey === "video" ? "url" : "poster_url"];
  if (typeof url !== "string" || !/^https?:\/\/\S+$/i.test(url)) throw new Error("Artifact URL unavailable");
  // Manju's media links expire well before the task does. Never send the API key to the CDN.
  const expiry = /[?&]exp=(\d+)(?:&|$)/.exec(url);
  if (expiry && Number(expiry[1]) <= utils.unixNow() + 5) {
    if (fresh) throw new Error("Manju returned an expired artifact URL");
    return { refreshTask: true };
  }
  return { method: ctx.clientRequest.method, url, credentialless: true };
}
