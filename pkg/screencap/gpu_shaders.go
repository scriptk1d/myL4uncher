package screencap

// GPUComputeInfo reports the status of the pure-Go WebGPU (gogpu/wgpu) hardware compute engine.
type GPUComputeInfo struct {
	Available   bool
	Backend     string
	AdapterName string
	DeviceType  string
}

const wgslBoxBlurPass = `
struct BlurParams {
	width: u32,
	height: u32,
	radius: u32,
	dir: u32,
};

@group(0) @binding(0) var<storage, read> src: array<u32>;
@group(0) @binding(1) var<storage, read_write> dst: array<u32>;
@group(0) @binding(2) var<uniform> params: BlurParams;

@compute @workgroup_size(16, 16, 1)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
	let x = gid.x;
	let y = gid.y;
	if (x >= params.width || y >= params.height) {
		return;
	}
	let w = i32(params.width);
	let h = i32(params.height);
	let r = i32(params.radius);
	let win = u32(2 * r + 1);
	var sr: u32 = 0u;
	var sg: u32 = 0u;
	var sb: u32 = 0u;
	var sa: u32 = 0u;
	if (params.dir == 0u) {
		let rowBase = y * params.width;
		for (var dx: i32 = -r; dx <= r; dx = dx + 1) {
			let sx = clamp(i32(x) + dx, 0, w - 1);
			let p = src[rowBase + u32(sx)];
			sr = sr + (p & 255u);
			sg = sg + ((p >> 8u) & 255u);
			sb = sb + ((p >> 16u) & 255u);
			sa = sa + ((p >> 24u) & 255u);
		}
	} else {
		for (var dy: i32 = -r; dy <= r; dy = dy + 1) {
			let sy = clamp(i32(y) + dy, 0, h - 1);
			let p = src[u32(sy) * params.width + x];
			sr = sr + (p & 255u);
			sg = sg + ((p >> 8u) & 255u);
			sb = sb + ((p >> 16u) & 255u);
			sa = sa + ((p >> 24u) & 255u);
		}
	}
	let outR = sr / win;
	let outG = sg / win;
	let outB = sb / win;
	let outA = sa / win;
	dst[y * params.width + x] = outR | (outG << 8u) | (outB << 16u) | (outA << 24u);
}
`

const wgslMosaic = `
struct MosaicParams {
	width: u32,
	height: u32,
	blockSize: u32,
	offX: i32,
	offY: i32,
	blocksX: u32,
	blocksY: u32,
	pad0: u32,
};

@group(0) @binding(0) var<storage, read> src: array<u32>;
@group(0) @binding(1) var<storage, read_write> dst: array<u32>;
@group(0) @binding(2) var<uniform> params: MosaicParams;

@compute @workgroup_size(8, 8, 1)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
	let bx = gid.x;
	let by = gid.y;
	if (bx >= params.blocksX || by >= params.blocksY) {
		return;
	}
	let blk = i32(params.blockSize);
	let w = i32(params.width);
	let h = i32(params.height);
	let gx = params.offX + i32(bx) * blk;
	let gy = params.offY + i32(by) * blk;
	let x0 = max(gx, 0);
	let y0 = max(gy, 0);
	let x1 = min(gx + blk, w);
	let y1 = min(gy + blk, h);
	if (x0 >= x1 || y0 >= y1) {
		return;
	}
	var sr: u32 = 0u;
	var sg: u32 = 0u;
	var sb: u32 = 0u;
	var sa: u32 = 0u;
	var cnt: u32 = 0u;
	for (var py: i32 = y0; py < y1; py = py + 1) {
		let rowBase = u32(py) * params.width;
		for (var px: i32 = x0; px < x1; px = px + 1) {
			let p = src[rowBase + u32(px)];
			sr = sr + (p & 255u);
			sg = sg + ((p >> 8u) & 255u);
			sb = sb + ((p >> 16u) & 255u);
			sa = sa + ((p >> 24u) & 255u);
			cnt = cnt + 1u;
		}
	}
	if (cnt == 0u) {
		return;
	}
	let avg = (sr / cnt) | ((sg / cnt) << 8u) | ((sb / cnt) << 16u) | ((sa / cnt) << 24u);
	for (var py: i32 = y0; py < y1; py = py + 1) {
		let rowBase = u32(py) * params.width;
		for (var px: i32 = x0; px < x1; px = px + 1) {
			dst[rowBase + u32(px)] = avg;
		}
	}
}
`

const wgslGrayscale = `
struct PixelFilterParams {
	pixelCount: u32,
	pad0: u32,
	pad1: u32,
	pad2: u32,
};

@group(0) @binding(0) var<storage, read> src: array<u32>;
@group(0) @binding(1) var<storage, read_write> dst: array<u32>;
@group(0) @binding(2) var<uniform> params: PixelFilterParams;

@compute @workgroup_size(256, 1, 1)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
	let idx = gid.x;
	if (idx >= params.pixelCount) {
		return;
	}
	let p = src[idx];
	let r = p & 255u;
	let g = (p >> 8u) & 255u;
	let b = (p >> 16u) & 255u;
	let a = (p >> 24u) & 255u;
	let y = (299u * r + 587u * g + 114u * b + 500u) / 1000u;
	dst[idx] = y | (y << 8u) | (y << 16u) | (a << 24u);
}
`

const wgslInvert = `
struct PixelFilterParams {
	pixelCount: u32,
	pad0: u32,
	pad1: u32,
	pad2: u32,
};

@group(0) @binding(0) var<storage, read> src: array<u32>;
@group(0) @binding(1) var<storage, read_write> dst: array<u32>;
@group(0) @binding(2) var<uniform> params: PixelFilterParams;

@compute @workgroup_size(256, 1, 1)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
	let idx = gid.x;
	if (idx >= params.pixelCount) {
		return;
	}
	let p = src[idx];
	dst[idx] = p ^ 0x00FFFFFFu;
}
`
