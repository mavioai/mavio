//! SIMD-accelerated RGBA image resizing and 3x3 sharpening for Mavio's
//! `libs/imaging` package, compiled to `wasm32-unknown-unknown` with `+simd128`.

mod palette;

use std::alloc::{Layout, alloc, dealloc};
use std::cell::RefCell;
use std::slice;

use fast_image_resize::images::{Image, ImageRef};
use fast_image_resize::{FilterType, PixelType, ResizeAlg, ResizeOptions, Resizer};

const ALIGN: usize = 16;

thread_local! {
    static RESIZER: RefCell<Resizer> = RefCell::new(Resizer::new());
    static SHARPEN_SCRATCH: RefCell<Vec<u8>> = const { RefCell::new(Vec::new()) };
}

/// Allocates a 16-byte-aligned buffer inside linear memory.
///
/// # Safety
/// Caller must release the buffer with [`img_dealloc`] using the exact `len`.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn img_alloc(len: usize) -> *mut u8 {
    if len == 0 {
        return std::ptr::null_mut();
    }
    let Ok(layout) = Layout::from_size_align(len, ALIGN) else {
        return std::ptr::null_mut();
    };
    unsafe { alloc(layout) }
}

/// Releases a buffer allocated by [`img_alloc`].
///
/// # Safety
/// `ptr` must have been returned by `img_alloc(len)` and not already freed.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn img_dealloc(ptr: *mut u8, len: usize) {
    if ptr.is_null() || len == 0 {
        return;
    }
    if let Ok(layout) = Layout::from_size_align(len, ALIGN) {
        unsafe { dealloc(ptr, layout) };
    }
}

/// Resizes an RGBA8 image from `(src_w, src_h)` to `(dst_w, dst_h)`.
/// `filter`: 0 = Bilinear (used for downscaling), 1 = CatmullRom (upscaling).
/// If `sharpen != 0`, applies the Jellyfin 3x3 sharpening kernel in place on `dst`.
/// Returns 0 on success, negative on error.
///
/// # Safety
/// `src_ptr` must hold `src_w * src_h * 4` bytes; `dst_ptr` must hold `dst_w * dst_h * 4` bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn img_resize_rgba(
    src_ptr: *const u8,
    src_w: u32,
    src_h: u32,
    dst_ptr: *mut u8,
    dst_w: u32,
    dst_h: u32,
    filter: u32,
    sharpen: u32,
) -> i32 {
    if src_ptr.is_null()
        || dst_ptr.is_null()
        || src_w == 0
        || src_h == 0
        || dst_w == 0
        || dst_h == 0
    {
        return -1;
    }
    let Some(src_len) = (src_w as usize)
        .checked_mul(src_h as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return -1;
    };
    let Some(dst_len) = (dst_w as usize)
        .checked_mul(dst_h as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return -1;
    };
    let src_bytes = unsafe { slice::from_raw_parts(src_ptr, src_len) };
    let dst_bytes = unsafe { slice::from_raw_parts_mut(dst_ptr, dst_len) };

    let Ok(src_img) = ImageRef::new(src_w, src_h, src_bytes, PixelType::U8x4) else {
        return -2;
    };
    let Ok(mut dst_img) = Image::from_slice_u8(dst_w, dst_h, dst_bytes, PixelType::U8x4) else {
        return -2;
    };

    let filter_type = match filter {
        0 => FilterType::Bilinear,
        _ => FilterType::CatmullRom,
    };
    let opts = ResizeOptions::new().resize_alg(ResizeAlg::Convolution(filter_type));

    let res = RESIZER.with(|cell| cell.borrow_mut().resize(&src_img, &mut dst_img, &opts));
    if res.is_err() {
        return -3;
    }

    if sharpen != 0 {
        sharpen_rgba_slice(dst_bytes, dst_w as usize, dst_h as usize);
    }
    0
}

/// Extracts 6 cover-driven palette colors (dominant, vibrant, muted, dark_surface,
/// light_surface, accent) as 18 RGB bytes into `out_rgb_ptr`.
///
/// # Safety
/// `src_ptr` must hold `w * h * 4` bytes; `out_rgb_ptr` must hold at least 18 writable bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn img_extract_palette(
    src_ptr: *const u8,
    w: u32,
    h: u32,
    out_rgb_ptr: *mut u8,
) -> i32 {
    if src_ptr.is_null() || out_rgb_ptr.is_null() || w == 0 || h == 0 {
        return -1;
    }
    let Some(len) = (w as usize)
        .checked_mul(h as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return -1;
    };
    let pix = unsafe { slice::from_raw_parts(src_ptr, len) };
    let pal = palette::extract_palette_rgba(pix, w as usize, h as usize);
    let out = unsafe { slice::from_raw_parts_mut(out_rgb_ptr, 18) };
    for (i, rgb) in pal.iter().enumerate() {
        out[i * 3..i * 3 + 3].copy_from_slice(rgb);
    }
    0
}

/// Applies the light 3x3 sharpening kernel (`1.4 * c - 0.1 * (up + down + left + right)`)
/// in place on an RGBA8/NRGBA8 image with edge clamping.
///
/// # Safety
/// `pix_ptr` must hold `w * h * 4` readable and writable bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn img_sharpen_rgba(pix_ptr: *mut u8, w: u32, h: u32) -> i32 {
    if pix_ptr.is_null() || w == 0 || h == 0 {
        return -1;
    }
    let Some(len) = (w as usize)
        .checked_mul(h as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return -1;
    };
    let pix = unsafe { slice::from_raw_parts_mut(pix_ptr, len) };
    sharpen_rgba_slice(pix, w as usize, h as usize);
    0
}

/// Exact match to Go's `Sharpen` (`int(1.4*c - 0.1*(u+d+l+r) + 0.5)` clamped to `[0, 255]`).
/// Processes 4 channels (1 RGBA pixel) in parallel using wasm32 SIMD128 where available.
pub fn sharpen_rgba_slice(pix: &mut [u8], w: usize, h: usize) {
    let stride = w * 4;
    SHARPEN_SCRATCH.with(|cell| {
        let mut scratch = cell.borrow_mut();
        scratch.clear();
        scratch.extend_from_slice(pix);
        let src = scratch.as_slice();

        for y in 0..h {
            let row = y * stride;
            let up = if y == 0 { row } else { row - stride };
            let down = if y + 1 == h { row } else { row + stride };

            for x in 0..w {
                let col = x * 4;
                let left = if x == 0 { col } else { col - 4 };
                let right = if x + 1 == w { col } else { col + 4 };
                sharpen_pixel(
                    &src[row + col..row + col + 4],
                    &src[up + col..up + col + 4],
                    &src[down + col..down + col + 4],
                    &src[row + left..row + left + 4],
                    &src[row + right..row + right + 4],
                    &mut pix[row + col..row + col + 4],
                );
            }
        }
    });
}

#[inline(always)]
fn sharpen_pixel(c: &[u8], u: &[u8], d: &[u8], l: &[u8], r: &[u8], dst: &mut [u8]) {
    #[cfg(all(target_arch = "wasm32", target_feature = "simd128"))]
    {
        use core::arch::wasm32::*;
        let load4 =
            |p: &[u8]| -> v128 { f32x4(p[0] as f32, p[1] as f32, p[2] as f32, p[3] as f32) };
        let vc = load4(c);
        let vn = f32x4_add(f32x4_add(load4(u), load4(d)), f32x4_add(load4(l), load4(r)));
        let v = f32x4_add(
            f32x4_add(
                f32x4_mul(f32x4_splat(1.4), vc),
                f32x4_mul(f32x4_splat(-0.1), vn),
            ),
            f32x4_splat(0.5),
        );
        let clamped = f32x4_pmin(f32x4_pmax(v, f32x4_splat(0.0)), f32x4_splat(255.0));
        let ints = i32x4_trunc_sat_f32x4(clamped);
        dst[0] = i32x4_extract_lane::<0>(ints) as u8;
        dst[1] = i32x4_extract_lane::<1>(ints) as u8;
        dst[2] = i32x4_extract_lane::<2>(ints) as u8;
        dst[3] = i32x4_extract_lane::<3>(ints) as u8;
    }
    #[cfg(not(all(target_arch = "wasm32", target_feature = "simd128")))]
    {
        for i in 0..4 {
            let v = 1.4f32 * (c[i] as f32)
                - 0.1f32 * (u[i] as f32 + d[i] as f32 + l[i] as f32 + r[i] as f32);
            dst[i] = ((v + 0.5) as i32).clamp(0, 255) as u8;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sharpen_uniform_and_edge() {
        let mut pix = vec![0u8; 5 * 5 * 4];
        for px in pix.as_chunks_mut::<4>().0 {
            *px = [50, 50, 50, 255];
        }
        let center = (2 * 5 + 2) * 4;
        pix[center..center + 4].copy_from_slice(&[250, 250, 250, 255]);
        sharpen_rgba_slice(&mut pix, 5, 5);
        assert_eq!(&pix[center..center + 4], &[255, 255, 255, 255]);
        let left = (2 * 5 + 1) * 4;
        assert_eq!(&pix[left..left + 4], &[30, 30, 30, 255]);
        assert_eq!(&pix[0..4], &[50, 50, 50, 255]);
    }
}
