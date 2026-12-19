const MODEL = "inmind/video/seedance-2-5-qcfl";
const RESOLUTION = "720p";
const ASPECT_RATIOS = ["auto", "16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const REFERENCES = ["input_reference", "input_images", "video_reference", "input_videos", "audio_references", "input_audios", "start_frame", "end_frame"];

export const meta = {
  apiVersion: 1,
  key: "huahuo",
  capabilities: ["video"],
  name: "HUAHUO",
  icon: "text:花火",
  version: "1.0.1",
  author: { name: "QuantumNous" },
  description: { en: "Video generation via HUAHUO", zh: "通过花火生成视频" },
  baseUrl: "https://huahuo.ccwu.cc",
  models: [MODEL],
  fetchMode: "per_task",
  protocols: ["openai_video", "video_generations"],
  requiredCapabilities: ["request-idempotency-key@1"],
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Video generation unit price", zh: "视频生成单价" } },
    size: { enum: ASPECT_RATIOS, description: { en: "Output aspect ratio", zh: "输出视频比例" } },
    resolution: { enum: [RESOLUTION], description: { en: "Output video resolution", zh: "输出视频分辨率" } },
  },
};

const taskStatuses = {
  submitting: "SUBMITTED",
  queued: "QUEUED",
  reserved: "IN_PROGRESS",
  processing: "IN_PROGRESS",
  in_progress: "IN_PROGRESS",
  review_required: "IN_PROGRESS",
  completed: "SUCCESS",
  failed: "FAILURE",
};

function requestAspectRatio({ size, width, height }) {
  if (ASPECT_RATIOS.includes(size)) return size;
  if (size == null && width == null && height == null) return "auto";
  if (size != null) {
    if (typeof size !== "string" || !/^\d+x\d+$/.test(size)) {
      throw new Error("size must be a supported aspect ratio or width x height");
    }
    [width, height] = size.split("x");
  }
  const w = Number(width);
  const h = Number(height);
  if (!Number.isSafeInteger(w) || !Number.isSafeInteger(h) || w <= 0 || h <= 0) {
    throw new Error("width and height must be positive integers");
  }
  const aspectRatio = ASPECT_RATIOS.slice(1).find((value) => {
    const [horizontal, vertical] = value.split(":").map(Number);
    return w / h === horizontal / vertical;
  });
  if (!aspectRatio) throw new Error("width and height must match a supported aspect ratio");
  return aspectRatio;
}

function videoRequest(input, model) {
  const metadata = typeof input.metadata === "string" ? JSON.parse(input.metadata) : (input.metadata ?? {});
  if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) {
    throw new Error("metadata must be a JSON object");
  }
  const request = { ...metadata, ...input };
  if (typeof request.prompt !== "string" || !request.prompt.trim()) {
    throw new Error("prompt is required");
  }
  if (request.n != null && request.n !== 1 && request.n !== "1") {
    throw new Error("HUAHUO supports one video per task");
  }
  const duration = request.seconds ?? request.duration ?? 5;
  const seconds = Number(duration);
  if ((typeof duration !== "string" && typeof duration !== "number") || !Number.isInteger(seconds) || seconds < 4 || seconds > 30) {
    throw new Error("seconds must be an integer between 4 and 30");
  }
  if (request.resolution != null && request.resolution !== RESOLUTION) {
    throw new Error("This HUAHUO model supports 720p resolution");
  }
  const body = {
    model,
    prompt: request.prompt,
    seconds: String(seconds),
    size: requestAspectRatio(request),
    resolution: RESOLUTION,
  };
  for (const field of REFERENCES) {
    if (request[field] != null) body[field] = request[field];
  }
  if (body.input_reference == null && body.input_images == null) {
    const image = request["input_reference[]"] ?? request.image;
    if (image != null) body.input_reference = image;
  }
  return body;
}

function decodeVideoRequest(ctx) {
  const input = ctx.body;
  let request;
  if (input.kind === "json" && input.value && typeof input.value === "object" && !Array.isArray(input.value)) {
    request = input.value;
  } else if (input.kind === "multipart") {
    request = Object.fromEntries(Object.entries(input.fields).map(([name, values]) => [name, values.length === 1 ? values[0] : values]));
  } else {
    throw new Error("A JSON object or multipart request is required");
  }
  const body = videoRequest(request, ctx.model);
  const usesReference = input.files?.length || REFERENCES.some((field) => body[field] != null);
  return {
    kind: "submit",
    model: ctx.model,
    action: usesReference ? "image_to_video" : "text_to_video",
    requestBody: body,
  };
}

export const protocols = {
  openai_video: {
    decodeRequest: decodeVideoRequest,
    render(_ctx, task) {
      const data = task.data ?? {};
      return {
        seconds: data.seconds,
        size: data.size,
        resolution: data.resolution,
        ...(task.status === "FAILURE" && { error: { code: "video_generation_failed", message: "Video generation failed" } }),
      };
    },
  },
  video_generations: { decodeRequest: decodeVideoRequest },
};

function videosURL(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "") + "/v1/videos";
}

export function buildSubmitRequest(ctx) {
  const key = ctx.requestHeaders?.["Idempotency-Key"] ?? ctx.publicTaskId;
  if (typeof key !== "string" || key.length === 0 || key.length > 128 || /[^A-Za-z0-9._-]/.test(key)) {
    throw new Error("Idempotency-Key must contain 1 to 128 letters, digits, dots, hyphens, or underscores");
  }
  const body = videoRequest(ctx.requestBody, ctx.upstreamModel || ctx.model);
  const headers = { Authorization: "Bearer " + ctx.apiKey, "Idempotency-Key": key };
  const url = videosURL(ctx);
  if (ctx.files?.length) {
    const parts = Object.entries(body).map(([name, value]) => ({
      name,
      value: typeof value === "object" ? JSON.stringify(value) : value,
    }));
    for (const file of ctx.files) {
      if (file.field !== "input_reference" && file.field !== "input_reference[]") {
        throw new Error("Only input_reference accepts file uploads");
      }
      parts.push({ name: file.field, fileRef: file.ref, filename: file.filename });
    }
    return { method: "POST", url, headers, bodyType: "multipart", parts };
  }
  headers["Content-Type"] = "application/json";
  return { method: "POST", url, headers, body };
}

export function extractUsage(ctx) {
  const { seconds, size, resolution } = videoRequest(ctx.requestBody, ctx.upstreamModel || ctx.model);
  return { seconds: Number(seconds), size, resolution };
}

export function parseSubmitResponse(_ctx, response) {
  const data = response.body;
  if (typeof data?.id !== "string" || !data.id.trim()) {
    throw new Error("HUAHUO did not return a video task ID");
  }
  return { taskId: data.id, taskData: data };
}

export function parseSubmitError(_ctx, response) {
  const error = response.body?.error;
  if (typeof error?.message !== "string" || !error.message.trim()) return null;
  return { code: typeof error.code === "string" ? error.code : undefined, message: error.message };
}

export function buildQueryRequest(ctx) {
  return {
    method: "GET",
    url: videosURL(ctx) + "/" + encodeURIComponent(ctx.taskId),
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

export function parseTaskResult(_ctx, body) {
  if (!Object.prototype.hasOwnProperty.call(taskStatuses, body?.status)) return { status: "UNKNOWN" };
  const status = taskStatuses[body.status];
  if (status === "FAILURE") {
    return { status, reason: body.error?.message || "HUAHUO video generation failed" };
  }
  const progress = body.progress;
  if (Number.isFinite(progress) && progress >= 0 && progress < 100) {
    return { status, progress: String(progress) + "%" };
  }
  return { status };
}

export function sanitizeTaskData(body, publicTaskId) {
  return { id: publicTaskId, status: body?.status, seconds: body?.seconds, size: body?.size, resolution: body?.resolution };
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("Video artifact not found");
  return {
    method: ctx.clientRequest.method,
    url: videosURL(ctx) + "/" + encodeURIComponent(ctx.upstreamTaskId) + "/content",
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}
