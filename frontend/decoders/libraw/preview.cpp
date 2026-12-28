#include <algorithm>
#include <cmath>
#include <cstddef>
#include <cstdint>
#include <vector>
#include <libraw/libraw.h>
#ifdef USE_DNGSDK
#include "dng_host.h"
#endif

namespace {
#ifdef USE_DNGSDK
dng_host host;
#endif
LibRaw raw;
libraw_processed_image_t *image;

struct Preview {
    unsigned source_width, source_height, width, height, bytes;
    const unsigned char *pixels;
};
Preview preview;
std::vector<unsigned char> reduced;

const Preview *reduce_linear(unsigned width, unsigned height, unsigned max_pixels) {
    const auto &sizes = raw.imgdata.sizes;
    const auto &data = raw.imgdata.rawdata;
    const bool mono = raw.imgdata.idata.colors == 1 && (data.raw_image || data.float_image);
    if (raw.imgdata.idata.filters || (!mono && !data.color3_image && !data.float3_image))
        return nullptr;
    const double scale = std::min(1., std::sqrt(double(max_pixels) / (double(width) * height)));
    const auto out_width = std::max(1u, unsigned(width * scale));
    const auto out_height = std::max(1u, unsigned(height * scale));
    const auto &color = raw.imgdata.color;
    const auto black = color.black;
    const auto white = std::max(black + 1, color.maximum);
    const auto channels = mono ? 1u : 3u;
    const auto sample_bytes = (mono ? data.float_image != nullptr : data.float3_image != nullptr)
        ? sizeof(float) : sizeof(unsigned short);
    if (sizes.raw_pitch < size_t(sizes.raw_width) * channels * sample_bytes)
        return nullptr;
    const bool camera_wb = std::isfinite(color.cam_mul[0]) && color.cam_mul[0] > 0 &&
                           std::isfinite(color.cam_mul[2]) && color.cam_mul[2] > 0;
    double balance[3];
    for (unsigned c = 0; c < 3; ++c) {
        const auto value = camera_wb ? color.cam_mul[c] : color.pre_mul[c];
        balance[c] = !color.as_shot_wb_applied && std::isfinite(value) && value > 0 ? value : 1.;
    }
    const auto neutral = *std::min_element(balance, balance + 3);
    const unsigned flip = unsigned(std::max(0, sizes.flip)) & 7;
    const unsigned display_width = flip & 4 ? out_height : out_width;
    const unsigned display_height = flip & 4 ? out_width : out_height;
    reduced.resize(size_t(display_width) * display_height * 3);
    for (unsigned y = 0; y < display_height; ++y) {
        for (unsigned x = 0; x < display_width; ++x) {
            unsigned sy = flip & 4 ? x : y;
            unsigned sx = flip & 4 ? y : x;
            if (flip & 2) sy = out_height - 1 - sy;
            if (flip & 1) sx = out_width - 1 - sx;
            const auto row = size_t(sizes.top_margin) + size_t(sy) * height / out_height;
            const auto col = size_t(sizes.left_margin) + size_t(sx) * width / out_width;
            if (row >= sizes.raw_height || col >= sizes.raw_width)
                return nullptr;
            const auto index = row * sizes.raw_pitch / sample_bytes + col * channels;
            double corrected[3];
            for (unsigned c = 0; c < 3; ++c) {
                const double value = mono ? (data.float_image ? double(data.float_image[index]) : data.raw_image[index])
                    : data.float3_image
                    ? reinterpret_cast<const float *>(data.float3_image)[index + c]
                    : reinterpret_cast<const unsigned short *>(data.color3_image)[index + c];
                const auto value_black = double(black) + color.cblack[mono ? 0 : c];
                corrected[c] = std::isfinite(value)
                    ? std::clamp((value - value_black) * (mono ? 1. : balance[c] / neutral) / (white - black), 0., 1.) : 0.;
            }
            for (unsigned c = 0; c < 3; ++c) {
                auto value = corrected[c];
                if (raw.imgdata.idata.colors == 3)
                    value = color.rgb_cam[c][0] * corrected[0] + color.rgb_cam[c][1] * corrected[1] +
                            color.rgb_cam[c][2] * corrected[2];
                const auto linear = std::isfinite(value) ? std::clamp(value, 0., 1.) : 0.;
                const auto rgb = linear <= .0031308 ? 12.92 * linear : 1.055 * std::pow(linear, 1. / 2.4) - .055;
                reduced[(size_t(y) * display_width + x) * 3 + c] = static_cast<unsigned char>(rgb * 255);
            }
        }
    }
    preview = {width, height, display_width, display_height, static_cast<unsigned>(reduced.size()), reduced.data()};
    return &preview;
}
}

extern "C" unsigned capabilities() {
    return LibRaw::capabilities();
}

extern "C" const char *decoder_name() {
    return raw.unpack_function_name();
}

extern "C" const Preview *decode_raw(void *data, size_t size, unsigned max_pixels,
                                    unsigned raw_memory_mb) {
    if (image) {
        LibRaw::dcraw_clear_mem(image);
        image = nullptr;
    }
    raw.recycle();
    if (!data || !size || !max_pixels || raw.open_buffer(data, size) != LIBRAW_SUCCESS)
        return nullptr;
    const auto &sizes = raw.imgdata.sizes;
    const auto width = sizes.width;
    const auto height = sizes.height;
    if (!width || !height || uint64_t(sizes.raw_width) * sizes.raw_height * 2 >
                                 uint64_t(raw_memory_mb) * 1024 * 1024)
        return nullptr;
    raw.imgdata.rawparams.max_raw_memory_mb = raw_memory_mb;
#ifdef USE_DNGSDK
    raw.set_dng_host(&host);
    raw.imgdata.rawparams.use_dngsdk = LIBRAW_DNG_DEFAULT;
    raw.imgdata.rawparams.options |= LIBRAW_RAWOPTIONS_DNGSDK_ZEROCOPY;
#endif
    raw.imgdata.params.half_size = uint64_t(width) * height > max_pixels;
    raw.imgdata.params.use_camera_wb = 1;
    raw.imgdata.params.user_qual = 0;
    if (raw.unpack() != LIBRAW_SUCCESS)
        return nullptr;
    // Linear DNG already contains developed color planes. Decimate directly
    // when a full-size dcraw intermediate would exceed the bounded heap.
    if (uint64_t(width) * height > max_pixels && !raw.imgdata.idata.filters) {
        if (const auto *image = reduce_linear(width, height, max_pixels))
            return image;
    }
    if (raw.dcraw_process() != LIBRAW_SUCCESS)
        return nullptr;
    int error = LIBRAW_SUCCESS;
    image = raw.dcraw_make_mem_image(&error);
    if (error != LIBRAW_SUCCESS || !image || image->type != LIBRAW_IMAGE_BITMAP ||
        image->bits != 8 || (image->colors != 3 && image->colors != 1))
        return nullptr;
    if (image->colors == 1) {
        reduced.resize(size_t(image->data_size) * 3);
        for (size_t pixel = 0; pixel < image->data_size; ++pixel)
            std::fill_n(reduced.data() + pixel * 3, 3, image->data[pixel]);
        preview = {width, height, image->width, image->height, static_cast<unsigned>(reduced.size()), reduced.data()};
        return &preview;
    }
    preview = {width, height, image->width, image->height, image->data_size, image->data};
    return &preview;
}
