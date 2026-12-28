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
    if (raw.imgdata.idata.filters || (!data.color3_image && !data.float3_image))
        return nullptr;
    const double scale = std::min(1., std::sqrt(double(max_pixels) / (double(width) * height)));
    const auto out_width = std::max(1u, unsigned(width * scale));
    const auto out_height = std::max(1u, unsigned(height * scale));
    const auto black = raw.imgdata.color.black;
    const auto white = std::max(black + 1, raw.imgdata.color.maximum);
    const auto sample_bytes = data.float3_image ? sizeof(float) : sizeof(unsigned short);
    if (sizes.raw_pitch < size_t(sizes.raw_width) * 3 * sample_bytes)
        return nullptr;
    reduced.resize(size_t(out_width) * out_height * 3);
    for (unsigned y = 0; y < out_height; ++y) {
        const auto row = size_t(sizes.top_margin) + size_t(y) * height / out_height;
        if (row >= sizes.raw_height)
            return nullptr;
        for (unsigned x = 0; x < out_width; ++x) {
            const auto col = size_t(sizes.left_margin) + size_t(x) * width / out_width;
            if (col >= sizes.raw_width)
                return nullptr;
            const auto index = row * sizes.raw_pitch / sample_bytes + col * 3;
            for (unsigned c = 0; c < 3; ++c) {
                const double value = data.float3_image
                    ? reinterpret_cast<const float *>(data.float3_image)[index + c]
                    : reinterpret_cast<const unsigned short *>(data.color3_image)[index + c];
                const auto linear = std::isfinite(value) ? std::clamp((value - black) / (white - black), 0., 1.) : 0.;
                const auto rgb = linear <= .0031308 ? 12.92 * linear : 1.055 * std::pow(linear, 1. / 2.4) - .055;
                reduced[(size_t(y) * out_width + x) * 3 + c] = static_cast<unsigned char>(rgb * 255);
            }
        }
    }
    preview = {width, height, out_width, out_height, static_cast<unsigned>(reduced.size()), reduced.data()};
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
        image->bits != 8 || image->colors != 3)
        return nullptr;
    preview = {width, height, image->width, image->height, image->data_size, image->data};
    return &preview;
}
