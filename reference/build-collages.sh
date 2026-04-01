#!/usr/bin/env bash
# build-collages.sh — composite wallpaper builder for the Watchmen theme
#
# Reads scene definitions from a YAML file, assigns source images to panel slots,
# and renders composite JPG wallpapers using ImageMagick. Each scene produces one
# output JPG at the target resolution, composed of a gradient or image background
# layered with midground and hero panels, each framed, rotated, and drop-shadowed.
#
# Dependencies: bash 4+, ImageMagick (magick or convert), yq
# Scene format:  SCENE_YAML_REFERENCE.md
# Usage:         bash scripts/build-collages.sh --help
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

src_dir_default="$repo_root/backgrounds-originals-graded"
out_dir_default="$repo_root/approved-color-v2"
scenes_file_default="$repo_root/scripts/classic-scenes.yaml"

if command -v magick >/dev/null 2>&1; then
  IM=(magick)
elif command -v convert >/dev/null 2>&1; then
  IM=(convert)
else
  echo "ImageMagick is required (magick or convert)." >&2
  exit 1
fi

# ---------------------------------------------------------------------------
# Defaults and global state
# ---------------------------------------------------------------------------
base_canvas_w=3840
base_canvas_h=2160
base_margin=84
canvas_w="$base_canvas_w"
canvas_h="$base_canvas_h"
margin="$base_margin"
frame="#dfc0b0"
hero_shadow="#000000c4"
mid_shadow="#00000096"
src_dir="$src_dir_default"
out_dir="$out_dir_default"
scenes_file="$scenes_file_default"
output_resolution="4k"
scene_file_output_resolution=""
scene_file_src_dir=""
scene_file_out_dir=""
color_mode="always"
bg_mode="default"
bg_style_override="default"
bg_brightness="0.82"
bg_saturation="75"
bg_image_blur="0"
bg_image_brightness="1.0"
bg_image_saturation="100"
bg_image_vignette="0"
bg_image_wash_blend="over"
bg_image_wash_opacity="0"
mid_brightness="0.82"
mid_saturation="75"
fg_brightness="1.00"
fg_saturation="100"
shadow_style="soft"
verbosity="verbose"
validate_only=0
probe_render=0
preview_contact_sheet=0
render_quality=93
tmp_dir="$(mktemp -d)"
build_report="$out_dir/watchmen-build-report.txt"
trap 'rm -rf "$tmp_dir"' EXIT

declare -a wallpaper_names=()
declare -a scene_layouts=()
declare -a scene_backgrounds=()
declare -a scene_bg_images=()
declare -a scene_bg_treatment_keys=()
declare -a scene_mid_treatment_keys=()
declare -a scene_fg_treatment_keys=()
declare -a scene_shadow_styles=()
declare -a scene_declared_hero_counts=()
declare -a scene_declared_mid_counts=()
declare -A treatment_brightness=()
declare -A treatment_saturation=()
declare -a scene_hero_slot_data=()
declare -a scene_mid_slot_data=()
declare -a scene_text_layer_data=()
declare -a scene_hero_slot_counts=()
declare -a scene_mid_slot_counts=()
declare -a scene_text_layer_counts=()
declare -A all_sources_set=()
declare -A _panel_dims=()
_first_nonempty_result=""
_treatment_value_result=""
_safe_x=0
_safe_y=0
_scaled_value_result=0
_geometry_result=""
_layout_offset_x=0
validation_warning_count=0
cli_src_dir_set=0
cli_out_dir_set=0
cli_output_resolution_set=0

# ---------------------------------------------------------------------------
# Argument parsing and environment fallbacks
# ---------------------------------------------------------------------------

# Prefix a filename with the resolved source directory.
src() {
  printf '%s/%s' "$src_dir" "$1"
}

usage() {
  cat <<EOF
Usage: $(basename "$0") [options]

Options:
  --src-dir PATH           Source image directory
  --out-dir PATH           Output directory
  --scenes-file PATH       Scene definition YAML file
  --output-resolution PRESET Output size preset: hd, qhd, 4k, 6k, uwqhd, or uw4k
  --color MODE             Color output: always, auto, or never
  --bg-mode MODE           Background mode: default or random
  --bg-style STYLE         Background style override: default, solid, vertical, diagonal, radial, or random
  --bg-brightness VALUE    Background brightness multiplier
  --bg-saturation VALUE    Background saturation percentage
  --bg-image-blur VALUE    Background image blur sigma
  --bg-image-brightness N  Background image brightness multiplier
  --bg-image-saturation N  Background image saturation percentage
  --bg-image-vignette N    Background image vignette strength (0-1)
  --bg-image-wash-blend M  Background wash blend mode
  --bg-image-wash-opacity N Background wash opacity (0-1)
  --mid-brightness VALUE   Midground brightness multiplier
  --mid-saturation VALUE   Midground saturation percentage
  --fg-brightness VALUE    Foreground brightness multiplier
  --fg-saturation VALUE    Foreground saturation percentage
  --shadow-style STYLE     Panel drop shadow style: soft or hard
  --validate-only          Parse, validate, assign, and sanity-check scenes without rendering
  --probe-render           Render a low-res preview pass (defaults to hd unless overridden)
  --preview-contact-sheet  Write a thumbnail contact sheet from the rendered scene outputs
  --brief                  Brief status output
  --silent                 No status output
  --help                   Show this help text

Env vars still work as fallback:
  SCENES_FILE SRC_DIR OUT_DIR OUTPUT_RESOLUTION
  COLOR_MODE
  BG_MODE BG_STYLE BG_BRIGHTNESS BG_SATURATION
  BG_IMAGE_BLUR BG_IMAGE_BRIGHTNESS BG_IMAGE_SATURATION
  BG_IMAGE_VIGNETTE BG_IMAGE_WASH_BLEND BG_IMAGE_WASH_OPACITY
  MID_BRIGHTNESS MID_SATURATION
  FG_BRIGHTNESS FG_SATURATION SHADOW_STYLE VERBOSITY
EOF
}

apply_env_fallbacks() {
  src_dir="${SRC_DIR:-$src_dir}"
  out_dir="${OUT_DIR:-$out_dir}"
  scenes_file="${SCENES_FILE:-$scenes_file}"
  output_resolution="${OUTPUT_RESOLUTION:-$output_resolution}"
  color_mode="${COLOR_MODE:-$color_mode}"
  bg_mode="${BG_MODE:-$bg_mode}"
  bg_style_override="${BG_STYLE:-$bg_style_override}"
  bg_brightness="${BG_BRIGHTNESS:-$bg_brightness}"
  bg_saturation="${BG_SATURATION:-$bg_saturation}"
  bg_image_blur="${BG_IMAGE_BLUR:-$bg_image_blur}"
  bg_image_brightness="${BG_IMAGE_BRIGHTNESS:-$bg_image_brightness}"
  bg_image_saturation="${BG_IMAGE_SATURATION:-$bg_image_saturation}"
  bg_image_vignette="${BG_IMAGE_VIGNETTE:-$bg_image_vignette}"
  bg_image_wash_blend="${BG_IMAGE_WASH_BLEND:-$bg_image_wash_blend}"
  bg_image_wash_opacity="${BG_IMAGE_WASH_OPACITY:-$bg_image_wash_opacity}"
  mid_brightness="${MID_BRIGHTNESS:-$mid_brightness}"
  mid_saturation="${MID_SATURATION:-$mid_saturation}"
  fg_brightness="${FG_BRIGHTNESS:-$fg_brightness}"
  fg_saturation="${FG_SATURATION:-$fg_saturation}"
  shadow_style="${SHADOW_STYLE:-$shadow_style}"
  verbosity="${VERBOSITY:-$verbosity}"
}

require_value() {
  local flag="$1"
  local value="${2:-}"
  if [[ -z "$value" || "$value" == --* ]]; then
    log_error "missing value for $flag"
    usage >&2
    exit 1
  fi
}

parse_args() {
  while (($#)); do
    case "$1" in
      --src-dir)
        require_value "$1" "${2:-}"
        src_dir="$2"
        cli_src_dir_set=1
        shift 2
        ;;
      --out-dir)
        require_value "$1" "${2:-}"
        out_dir="$2"
        cli_out_dir_set=1
        shift 2
        ;;
      --scenes-file)
        require_value "$1" "${2:-}"
        scenes_file="$2"
        shift 2
        ;;
      --output-resolution)
        require_value "$1" "${2:-}"
        output_resolution="$2"
        cli_output_resolution_set=1
        shift 2
        ;;
      --color)
        require_value "$1" "${2:-}"
        color_mode="$2"
        shift 2
        ;;
      --bg-mode)
        require_value "$1" "${2:-}"
        bg_mode="$2"
        shift 2
        ;;
      --bg-style)
        require_value "$1" "${2:-}"
        bg_style_override="$2"
        shift 2
        ;;
      --bg-brightness)
        require_value "$1" "${2:-}"
        bg_brightness="$2"
        shift 2
        ;;
      --bg-saturation)
        require_value "$1" "${2:-}"
        bg_saturation="$2"
        shift 2
        ;;
      --bg-image-blur)
        require_value "$1" "${2:-}"
        bg_image_blur="$2"
        shift 2
        ;;
      --bg-image-brightness)
        require_value "$1" "${2:-}"
        bg_image_brightness="$2"
        shift 2
        ;;
      --bg-image-saturation)
        require_value "$1" "${2:-}"
        bg_image_saturation="$2"
        shift 2
        ;;
      --bg-image-vignette)
        require_value "$1" "${2:-}"
        bg_image_vignette="$2"
        shift 2
        ;;
      --bg-image-wash-blend)
        require_value "$1" "${2:-}"
        bg_image_wash_blend="$2"
        shift 2
        ;;
      --bg-image-wash-opacity)
        require_value "$1" "${2:-}"
        bg_image_wash_opacity="$2"
        shift 2
        ;;
      --mid-brightness)
        require_value "$1" "${2:-}"
        mid_brightness="$2"
        shift 2
        ;;
      --mid-saturation)
        require_value "$1" "${2:-}"
        mid_saturation="$2"
        shift 2
        ;;
      --fg-brightness)
        require_value "$1" "${2:-}"
        fg_brightness="$2"
        shift 2
        ;;
      --fg-saturation)
        require_value "$1" "${2:-}"
        fg_saturation="$2"
        shift 2
        ;;
      --shadow-style)
        require_value "$1" "${2:-}"
        shadow_style="$2"
        shift 2
        ;;
      --validate-only)
        validate_only=1
        shift
        ;;
      --probe-render)
        probe_render=1
        shift
        ;;
      --preview-contact-sheet)
        preview_contact_sheet=1
        shift
        ;;
      --brief)
        verbosity="brief"
        shift
        ;;
      --silent)
        verbosity="silent"
        shift
        ;;
      --help|-h)
        usage
        exit 0
        ;;
      *)
        log_error "unknown option: $1"
        usage >&2
        exit 1
        ;;
    esac
  done
}

# ---------------------------------------------------------------------------
# Scene and slot loading
# ---------------------------------------------------------------------------

# Previously 7-8 separate yq calls; now 2: one for scene fields, one for treatments.
load_scenes() {
  if [[ ! -f "$scenes_file" ]]; then
    log_error "missing scenes file: $scenes_file"
    exit 1
  fi

  if ! command -v yq >/dev/null 2>&1; then
    log_error "yq is required to read scenes from $scenes_file"
    exit 1
  fi

  scene_file_output_resolution="$(yq -r '.output_resolution // ""' "$scenes_file")"
  scene_file_src_dir="$(yq -r '.src_dir // ""' "$scenes_file")"
  scene_file_out_dir="$(yq -r '.out_dir // ""' "$scenes_file")"

  while IFS=$'\t' read -r name layout background bg_key mid_key fg_key shadow; do
    wallpaper_names+=("$name")
    scene_layouts+=("$layout")
    scene_backgrounds+=("$background")
    scene_bg_images+=("")
    scene_bg_treatment_keys+=("$bg_key")
    scene_mid_treatment_keys+=("$mid_key")
    scene_fg_treatment_keys+=("$fg_key")
    scene_shadow_styles+=("$shadow")
  done < <(yq -r '.scenes[] | [
      .name,
      .layout,
      ((.background[0]) + "|" + (.background[1]) + "|" + (.background[2])),
      (.treatment.bg // ""),
      (.treatment.mid // ""),
      (.treatment.fg // ""),
      (.shadow // "")
    ] | join("\t")' "$scenes_file")

  while IFS=$'\t' read -r idx bg_image; do
    scene_bg_images[$idx]="$bg_image"
  done < <(yq -r '.scenes | to_entries[] | [
      .key,
      ((.value.bg_image // null) |
        if . == null then
          ""
        else
          [
            (.source // ""),
            (.fit // ""),
            (.blur // ""),
            (.brightness // ""),
            (.saturation // ""),
            (.colorize // ""),
            (.colorize_amount // ""),
            (.vignette // ""),
            (.wash_blend // ""),
            (.wash_opacity // "")
          ] | join("|")
        end)
    ] | join("\t")' "$scenes_file")

  treatment_brightness=()
  treatment_saturation=()
  while IFS=$'\t' read -r name brightness saturation; do
    [[ -z "$name" ]] && continue
    treatment_brightness["$name"]="$brightness"
    treatment_saturation["$name"]="$saturation"
  done < <(yq -r '.treatments // {} | to_entries[] | "\(.key)\t\(.value.brightness // "")\t\(.value.saturation // "")"' "$scenes_file")

  if ((${#wallpaper_names[@]} == 0)); then
    log_error "no scenes defined in $scenes_file"
    exit 1
  fi

  local scene_shadow
  for scene_shadow in "${scene_shadow_styles[@]}"; do
    case "$scene_shadow" in
      ""|soft|hard) ;;
      *)
        log_error "invalid scene shadow style in $scenes_file: $scene_shadow"
        exit 1
        ;;
    esac
  done

  log_verbose "$(style_muted "Loaded") $(style_accent "${#wallpaper_names[@]}") $(style_muted "scenes from") $(style_path "$scenes_file")"
}

# Preload all slot data in 2 yq calls total; eliminates per-call yq invocations
# during validation, assignment, and rendering.
load_slot_data() {
  local i idx slot

  while IFS=$'\t' read -r idx slot; do
    if [[ -n "${scene_hero_slot_data[$idx]:-}" ]]; then
      scene_hero_slot_data[$idx]+=$'\n'"$slot"
    else
      scene_hero_slot_data[$idx]="$slot"
    fi
  done < <(yq -r '.scenes | to_entries[] | .key as $i | (.value.hero_slots // [])[] |
      "\($i)\t\(if length >= 6 then "\(.[0])|\(.[1])|\(.[2])|\(.[3])|\(.[4])|\(.[5])" else "\(.[0])|\(.[1])|\(.[2])|\(.[3])|\(.[4])|" end)"' \
    "$scenes_file")

  while IFS=$'\t' read -r idx slot; do
    if [[ -n "${scene_mid_slot_data[$idx]:-}" ]]; then
      scene_mid_slot_data[$idx]+=$'\n'"$slot"
    else
      scene_mid_slot_data[$idx]="$slot"
    fi
  done < <(yq -r '.scenes | to_entries[] | .key as $i | (.value.mid_slots // [])[] |
      "\($i)\t\(if length >= 6 then "\(.[0])|\(.[1])|\(.[2])|\(.[3])|\(.[4])|\(.[5])" else "\(.[0])|\(.[1])|\(.[2])|\(.[3])|\(.[4])|" end)"' \
    "$scenes_file")

  while IFS=$'\t' read -r idx layer; do
    if [[ -n "${scene_text_layer_data[$idx]:-}" ]]; then
      scene_text_layer_data[$idx]+=$'\n'"$layer"
    else
      scene_text_layer_data[$idx]="$layer"
    fi
  done < <(yq -r '.scenes | to_entries[] | .key as $i | (.value.text_layers // [])[] |
      [
        ($i | tostring),
        ([
          ((.text // "") | @base64),
          (.mode // ""),
          ((.font // "") | @base64),
          (.fill // ""),
          (.stroke_color // ""),
          ((.stroke_width // "") | tostring),
          ((.point_size // "") | tostring),
          ((.kerning // "") | tostring),
          ((.interline_spacing // "") | tostring),
          ((.opacity // "") | tostring),
          (.gravity // ""),
          ((.x // "") | tostring),
          ((.y // "") | tostring),
          ((.width // "") | tostring),
          ((.height // "") | tostring),
          ((.rotate // "") | tostring)
        ] | join("|"))
      ] | @tsv' "$scenes_file")

  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    if [[ -z "${scene_hero_slot_data[$i]:-}" ]]; then
      scene_hero_slot_counts[$i]=0
    else
      scene_hero_slot_counts[$i]=$(wc -l <<< "${scene_hero_slot_data[$i]}")
    fi
    if [[ -z "${scene_mid_slot_data[$i]:-}" ]]; then
      scene_mid_slot_counts[$i]=0
    else
      scene_mid_slot_counts[$i]=$(wc -l <<< "${scene_mid_slot_data[$i]}")
    fi
    if [[ -z "${scene_text_layer_data[$i]:-}" ]]; then
      scene_text_layer_counts[$i]=0
    else
      scene_text_layer_counts[$i]=$(wc -l <<< "${scene_text_layer_data[$i]}")
    fi
  done
}

# Reads from the preloaded slot cache; no yq invocation.
slot_lines() {
  local scene_idx="$1"
  local layer="$2"
  case "$layer" in
    hero)
      [[ -n "${scene_hero_slot_data[$scene_idx]:-}" ]] && printf '%s\n' "${scene_hero_slot_data[$scene_idx]}"
      ;;
    mid)
      [[ -n "${scene_mid_slot_data[$scene_idx]:-}" ]] && printf '%s\n' "${scene_mid_slot_data[$scene_idx]}"
      ;;
    text)
      [[ -n "${scene_text_layer_data[$scene_idx]:-}" ]] && printf '%s\n' "${scene_text_layer_data[$scene_idx]}"
      ;;
    *)
      echo "unknown slot layer: $layer" >&2
      exit 1
      ;;
  esac
}

# ---------------------------------------------------------------------------
# Validation
# ---------------------------------------------------------------------------

validate_slot_block() {
  local scene_idx="$1"
  local layer="$2"
  local scene_name="${wallpaper_names[$scene_idx]}"
  local label="${scene_name} ${layer}_slots"
  local max_w max_h rotate x y slot_treatment_key
  local slot_index=0

  while IFS='|' read -r max_w max_h rotate x y slot_treatment_key; do
    if ! is_number "$max_w" || ! number_gt "$max_w" "0"; then
      log_error "invalid ${label}[$slot_index] width: $max_w"
      exit 1
    fi
    if ! is_number "$max_h" || ! number_gt "$max_h" "0"; then
      log_error "invalid ${label}[$slot_index] height: $max_h"
      exit 1
    fi
    if ! is_number "$rotate"; then
      log_error "invalid ${label}[$slot_index] rotation: $rotate"
      exit 1
    fi
    if ! is_number "$x"; then
      log_error "invalid ${label}[$slot_index] x position: $x"
      exit 1
    fi
    if ! is_number "$y"; then
      log_error "invalid ${label}[$slot_index] y position: $y"
      exit 1
    fi
    validate_treatment_key "$slot_treatment_key" "${label}[$slot_index]"
    slot_index=$((slot_index + 1))
  done < <(slot_lines "$scene_idx" "$layer")
}

validate_text_layer_block() {
  local scene_idx="$1"
  local scene_name="${wallpaper_names[$scene_idx]}"
  local label="${scene_name} text_layers"
  local layer_index=0
  local encoded_text mode encoded_font fill stroke_color stroke_width point_size
  local kerning interline_spacing opacity gravity x y width height rotate
  local decoded_text

  while IFS='|' read -r encoded_text mode encoded_font fill stroke_color stroke_width point_size \
    kerning interline_spacing opacity gravity x y width height rotate; do
    decoded_text="$(decode_base64 "$encoded_text")"

    if [[ -z "$decoded_text" ]]; then
      log_error "${label}[$layer_index] must define non-empty text"
      exit 1
    fi

    validate_text_mode "$mode" "${label}[$layer_index].mode"
    validate_gravity "$gravity" "${label}[$layer_index].gravity"
    [[ -z "$stroke_width" ]] || validate_nonnegative_number "$stroke_width" "${label}[$layer_index].stroke_width"
    [[ -z "$point_size" ]] || validate_positive_integer "$point_size" "${label}[$layer_index].point_size"
    [[ -z "$kerning" ]] || validate_nonnegative_number "$kerning" "${label}[$layer_index].kerning"
    [[ -z "$interline_spacing" ]] || validate_integer "$interline_spacing" "${label}[$layer_index].interline_spacing"
    [[ -z "$opacity" ]] || validate_number_range "$opacity" "0" "1" "${label}[$layer_index].opacity"
    [[ -z "$rotate" ]] || validate_signed_number "$rotate" "${label}[$layer_index].rotate"

    if [[ -z "$x" || -z "$y" ]]; then
      log_error "${label}[$layer_index] must define x and y"
      exit 1
    fi

    validate_integer "$x" "${label}[$layer_index].x"
    validate_integer "$y" "${label}[$layer_index].y"
    [[ -z "$width" ]] || validate_positive_integer "$width" "${label}[$layer_index].width"
    [[ -z "$height" ]] || validate_positive_integer "$height" "${label}[$layer_index].height"

    if [[ "$mode" == "caption" && -z "$width" ]]; then
      log_error "${label}[$layer_index].width is required when mode=caption"
      exit 1
    fi

    layer_index=$((layer_index + 1))
  done < <(slot_lines "$scene_idx" text)
}

validate_scene_definitions() {
  local i scene_name scene_layout background bg_style bg_a bg_b
  local -A seen_names=()

  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    scene_name="${wallpaper_names[$i]}"
    scene_layout="${scene_layouts[$i]}"
    background="${scene_backgrounds[$i]}"

    if [[ -z "$scene_name" ]]; then
      log_error "scene at index $i is missing name"
      exit 1
    fi
    if [[ -n "${seen_names[$scene_name]:-}" ]]; then
      log_error "duplicate scene name: $scene_name"
      exit 1
    fi
    seen_names["$scene_name"]=1

    if [[ -z "$scene_layout" ]]; then
      log_error "scene $scene_name is missing layout"
      exit 1
    fi

    IFS='|' read -r bg_style bg_a bg_b <<< "$background"
    case "$bg_style" in
      solid|vertical|diagonal|radial) ;;
      *)
        log_error "invalid background style for $scene_name: $bg_style"
        exit 1
        ;;
    esac
    if [[ -z "$bg_a" || -z "$bg_b" ]]; then
      log_error "scene $scene_name must define both background colors"
      exit 1
    fi

    validate_treatment_key "${scene_bg_treatment_keys[$i]:-}" "$scene_name treatment.bg"
    validate_treatment_key "${scene_mid_treatment_keys[$i]:-}" "$scene_name treatment.mid"
    validate_treatment_key "${scene_fg_treatment_keys[$i]:-}" "$scene_name treatment.fg"

    if ((${scene_hero_slot_counts[$i]:-0} == 0)); then
      log_error "scene $scene_name must define at least one hero slot"
      exit 1
    fi
    if ((${scene_mid_slot_counts[$i]:-0} == 0)); then
      log_error "scene $scene_name must define at least one mid slot"
      exit 1
    fi

    validate_slot_block "$i" hero
    validate_slot_block "$i" mid
    validate_text_layer_block "$i"
  done
}

check_slot_geometry() {
  local scene_name="$1"
  local layer="$2"
  local slot_index="$3"
  local max_w="$4"
  local max_h="$5"
  local x="$6"
  local y="$7"
  local scaled_max_w scaled_max_h scaled_x scaled_y

  scale_layout_size_value "$max_w"; scaled_max_w="$_scaled_value_result"
  scale_layout_size_value "$max_h"; scaled_max_h="$_scaled_value_result"
  scale_layout_pos_value "$x" x; scaled_x="$_scaled_value_result"
  scale_layout_pos_value "$y" y; scaled_y="$_scaled_value_result"

  if (( scaled_x < 0 || scaled_y < 0 || scaled_x + scaled_max_w > canvas_w || scaled_y + scaled_max_h > canvas_h )); then
    warn_validation "scene ${scene_name} ${layer}_slots[$slot_index] extends beyond the canvas before clamping: x=${scaled_x} y=${scaled_y} w=${scaled_max_w} h=${scaled_max_h}"
  fi

  if (( scaled_max_w < margin * 2 || scaled_max_h < margin * 2 )); then
    warn_validation "scene ${scene_name} ${layer}_slots[$slot_index] is very small at target resolution: ${scaled_max_w}x${scaled_max_h}"
  fi
}

validate_scene_geometries() {
  local i scene_name max_w max_h rotate x y slot_treatment_key slot_index

  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    scene_name="${wallpaper_names[$i]}"

    slot_index=0
    while IFS='|' read -r max_w max_h rotate x y slot_treatment_key; do
      check_slot_geometry "$scene_name" "hero" "$slot_index" "$max_w" "$max_h" "$x" "$y"
      slot_index=$((slot_index + 1))
    done < <(slot_lines "$i" hero)

    slot_index=0
    while IFS='|' read -r max_w max_h rotate x y slot_treatment_key; do
      check_slot_geometry "$scene_name" "mid" "$slot_index" "$max_w" "$max_h" "$x" "$y"
      slot_index=$((slot_index + 1))
    done < <(slot_lines "$i" mid)
  done
}

apply_preview_modes() {
  if (( validate_only && probe_render )); then
    log_error "--validate-only and --probe-render cannot be used together"
    exit 1
  fi

  if (( validate_only && preview_contact_sheet )); then
    log_error "--validate-only and --preview-contact-sheet cannot be used together"
    exit 1
  fi

  if (( probe_render )); then
    if (( ! cli_output_resolution_set )); then
      output_resolution="hd"
    fi
    render_quality=82
  fi
}

validate_settings() {
  case "$bg_mode" in
    default|random) ;;
    *)
      echo "invalid --bg-mode: $bg_mode" >&2
      exit 1
      ;;
  esac

  case "$bg_style_override" in
    default|solid|vertical|diagonal|radial|random) ;;
    *)
      echo "invalid --bg-style: $bg_style_override" >&2
      exit 1
      ;;
  esac

  case "$verbosity" in
    verbose|brief|silent) ;;
    *)
      echo "invalid verbosity: $verbosity" >&2
      exit 1
      ;;
  esac

  case "$color_mode" in
    auto|always|never) ;;
    *)
      log_error "invalid --color: $color_mode"
      exit 1
      ;;
  esac

  case "$shadow_style" in
    soft|hard) ;;
    *)
      echo "invalid --shadow-style: $shadow_style" >&2
      exit 1
      ;;
  esac

  validate_output_resolution "$output_resolution" "--output-resolution"
  [[ -z "$scene_file_output_resolution" ]] || validate_output_resolution "$scene_file_output_resolution" "scene file output_resolution"

  validate_nonnegative_number "$bg_image_blur" "--bg-image-blur"
  validate_nonnegative_number "$bg_image_brightness" "--bg-image-brightness"
  validate_nonnegative_number "$bg_image_saturation" "--bg-image-saturation"
  validate_number_range "$bg_image_vignette" "0" "1" "--bg-image-vignette"
  validate_wash_blend "$bg_image_wash_blend" "--bg-image-wash-blend"
  validate_number_range "$bg_image_wash_opacity" "0" "1" "--bg-image-wash-opacity"

  local i scene_name bg_image_spec
  local img_source img_fit img_blur img_brightness img_saturation
  local img_colorize img_colorize_amount img_vignette img_wash_blend img_wash_opacity
  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    bg_image_spec="${scene_bg_images[$i]:-}"
    [[ -z "$bg_image_spec" ]] && continue
    scene_name="${wallpaper_names[$i]}"
    IFS='|' read -r img_source img_fit img_blur img_brightness img_saturation \
      img_colorize img_colorize_amount img_vignette img_wash_blend img_wash_opacity <<< "$bg_image_spec"

    if [[ -z "$img_source" ]]; then
      echo "bg_image.source is required when bg_image is set for $scene_name" >&2
      exit 1
    fi

    if [[ -n "$img_fit" ]]; then
      case "$img_fit" in
        fill|fit|stretch) ;;
        *)
          echo "invalid bg_image.fit for $scene_name: $img_fit" >&2
          exit 1
          ;;
      esac
    fi

    [[ -z "$img_blur" ]] || validate_nonnegative_number "$img_blur" "bg_image.blur for $scene_name"
    [[ -z "$img_brightness" ]] || validate_nonnegative_number "$img_brightness" "bg_image.brightness for $scene_name"
    [[ -z "$img_saturation" ]] || validate_nonnegative_number "$img_saturation" "bg_image.saturation for $scene_name"
    [[ -z "$img_colorize_amount" ]] || validate_number_range "$img_colorize_amount" "0" "100" "bg_image.colorize_amount for $scene_name"
    [[ -z "$img_vignette" ]] || validate_number_range "$img_vignette" "0" "1" "bg_image.vignette for $scene_name"
    [[ -z "$img_wash_blend" ]] || validate_wash_blend "$img_wash_blend" "bg_image.wash_blend for $scene_name"
    [[ -z "$img_wash_opacity" ]] || validate_number_range "$img_wash_opacity" "0" "1" "bg_image.wash_opacity for $scene_name"
  done

  if [[ ! -d "$src_dir" ]]; then
    log_error "source directory not found: $src_dir"
    exit 1
  fi

  if ! command -v base64 >/dev/null 2>&1; then
    local i
    for ((i=0; i<${#scene_text_layer_counts[@]}; i++)); do
      if (( ${scene_text_layer_counts[$i]:-0} > 0 )); then
        log_error "base64 is required when using text_layers"
        exit 1
      fi
    done
  fi
}

# ---------------------------------------------------------------------------
# Canvas resolution and coordinate scaling
# ---------------------------------------------------------------------------

validate_output_resolution() {
  local value="$1"
  local label="$2"
  case "$value" in
    hd|qhd|4k|6k|uwqhd|uw4k) ;;
    *)
      log_error "invalid $label: $value"
      exit 1
      ;;
  esac
}

set_canvas_size_from_resolution() {
  local preset="$1"
  local scaled_base_w

  case "$preset" in
    hd)
      canvas_w=1920
      canvas_h=1080
      ;;
    qhd)
      canvas_w=2560
      canvas_h=1440
      ;;
    4k)
      canvas_w=3840
      canvas_h=2160
      ;;
    6k)
      canvas_w=5760
      canvas_h=3240
      ;;
    uwqhd)
      canvas_w=3440
      canvas_h=1440
      ;;
    uw4k)
      canvas_w=5120
      canvas_h=2160
      ;;
    *)
      log_error "unknown output resolution preset: $preset"
      exit 1
      ;;
  esac

  margin=$(( (base_margin * canvas_h + base_canvas_h / 2) / base_canvas_h ))
  scaled_base_w=$(( (base_canvas_w * canvas_h + base_canvas_h / 2) / base_canvas_h ))
  _layout_offset_x=$(( (canvas_w - scaled_base_w) / 2 ))
  if (( _layout_offset_x < 0 )); then
    _layout_offset_x=0
  fi
}

resolve_scene_file_path() {
  local base_file="$1"
  local raw_path="$2"
  local base_dir

  if [[ -z "$raw_path" ]]; then
    printf '\n'
    return 0
  fi

  if [[ "$raw_path" == /* ]]; then
    printf '%s\n' "$raw_path"
    return 0
  fi

  base_dir="$(cd "$(dirname "$base_file")" && pwd -P)"
  printf '%s/%s\n' "$base_dir" "$raw_path"
}

apply_scene_file_overrides() {
  if (( ! cli_output_resolution_set )) && [[ -n "$scene_file_output_resolution" ]]; then
    output_resolution="$scene_file_output_resolution"
  fi

  if (( ! cli_src_dir_set )) && [[ -n "$scene_file_src_dir" ]]; then
    src_dir="$(resolve_scene_file_path "$scenes_file" "$scene_file_src_dir")"
  fi

  if (( ! cli_out_dir_set )) && [[ -n "$scene_file_out_dir" ]]; then
    out_dir="$(resolve_scene_file_path "$scenes_file" "$scene_file_out_dir")"
  fi
}

# ---------------------------------------------------------------------------
# Numeric helpers and validators
# ---------------------------------------------------------------------------

is_number() {
  [[ "$1" =~ ^-?[0-9]+([.][0-9]+)?$ ]]
}

is_integer() {
  [[ "$1" =~ ^-?[0-9]+$ ]]
}

number_between_inclusive() {
  awk -v value="$1" -v min="$2" -v max="$3" 'BEGIN { exit !(value >= min && value <= max) }'
}

number_gte() {
  awk -v value="$1" -v min="$2" 'BEGIN { exit !(value >= min) }'
}

number_gt() {
  awk -v value="$1" -v min="$2" 'BEGIN { exit !(value > min) }'
}

validate_nonnegative_number() {
  local value="$1"
  local label="$2"
  if ! is_number "$value" || ! number_gte "$value" "0"; then
    log_error "invalid $label: $value"
    exit 1
  fi
}

validate_signed_number() {
  local value="$1"
  local label="$2"
  if ! is_number "$value"; then
    log_error "invalid $label: $value"
    exit 1
  fi
}

validate_integer() {
  local value="$1"
  local label="$2"
  if ! is_integer "$value"; then
    log_error "invalid $label: $value"
    exit 1
  fi
}

validate_positive_integer() {
  local value="$1"
  local label="$2"
  if ! is_integer "$value" || (( value <= 0 )); then
    log_error "invalid $label: $value"
    exit 1
  fi
}

validate_number_range() {
  local value="$1"
  local min="$2"
  local max="$3"
  local label="$4"
  if ! is_number "$value" || ! number_between_inclusive "$value" "$min" "$max"; then
    log_error "invalid $label: $value"
    exit 1
  fi
}

validate_wash_blend() {
  local value="$1"
  local label="$2"
  case "$value" in
    over|multiply|overlay|soft-light|screen|hard-light) ;;
    *)
      log_error "invalid $label: $value"
      exit 1
      ;;
  esac
}

validate_text_mode() {
  local value="$1"
  local label="$2"
  case "$value" in
    ""|label|caption) ;;
    *)
      log_error "invalid $label: $value"
      exit 1
      ;;
  esac
}

validate_gravity() {
  local value="$1"
  local label="$2"
  case "$value" in
    ""|northwest|north|northeast|west|center|east|southwest|south|southeast) ;;
    *)
      log_error "invalid $label: $value"
      exit 1
      ;;
  esac
}

validate_treatment_key() {
  local key="$1"
  local label="$2"
  [[ -z "$key" ]] && return 0
  if [[ -z "${treatment_brightness[$key]:-}" && -z "${treatment_saturation[$key]:-}" ]]; then
    log_error "unknown treatment key for $label: $key"
    exit 1
  fi
}

compose_mode() {
  case "$1" in
    over) printf 'Over\n' ;;
    multiply) printf 'Multiply\n' ;;
    overlay) printf 'Overlay\n' ;;
    soft-light) printf 'SoftLight\n' ;;
    screen) printf 'Screen\n' ;;
    hard-light) printf 'HardLight\n' ;;
    *)
      log_error "unknown compose mode: $1"
      exit 1
      ;;
  esac
}

scale_layout_size_value() {
  local value="$1"
  _scaled_value_result=$(( (value * canvas_h + base_canvas_h / 2) / base_canvas_h ))
}

scale_layout_pos_value() {
  local value="$1"
  local axis="$2"

  scale_layout_size_value "$value"
  if [[ "$axis" == "x" ]]; then
    _scaled_value_result=$(( _scaled_value_result + _layout_offset_x ))
  fi
}

decode_base64() {
  local value="$1"
  if [[ -z "$value" ]]; then
    return 0
  fi
  if printf '%s' "$value" | base64 --decode 2>/dev/null; then
    return 0
  fi
  printf '%s' "$value" | base64 -d 2>/dev/null
}

format_geometry() {
  local x="$1"
  local y="$2"
  local gx gy

  if (( x >= 0 )); then
    gx="+$x"
  else
    gx="$x"
  fi

  if (( y >= 0 )); then
    gy="+$y"
  else
    gy="$y"
  fi

  _geometry_result="${gx}${gy}"
}

# ---------------------------------------------------------------------------
# Logging and terminal output
# ---------------------------------------------------------------------------

log_verbose() {
  if [[ "$verbosity" == "verbose" ]]; then
    printf '%s\n' "$*"
  fi
}

colors_enabled() {
  if [[ -n "${NO_COLOR:-}" ]]; then
    return 1
  fi

  if [[ -n "${CLICOLOR_FORCE:-}" && "${CLICOLOR_FORCE:-0}" != "0" ]]; then
    return 0
  fi

  case "$color_mode" in
    always) return 0 ;;
    never) return 1 ;;
    auto) [[ -t 1 ]] ;;
  esac
}

sgr() {
  if colors_enabled; then
    printf '\033[%sm' "$1"
  fi
}

reset_style() {
  sgr "0"
}

style_text() {
  local code="$1"
  shift
  if colors_enabled; then
    printf '%s%s%s' "$(sgr "$code")" "$*" "$(reset_style)"
  else
    printf '%s' "$*"
  fi
}

style_info() { style_text "1;36" "$*"; }
style_success() { style_text "1;32" "$*"; }
style_warn() { style_text "1;33" "$*"; }
style_error() { style_text "1;31" "$*"; }
style_muted() { style_text "2" "$*"; }
style_accent() { style_text "1;34" "$*"; }
style_path() { style_text "36" "$*"; }
style_scene() { style_text "1" "$*"; }

log_error() {
  printf '%s\n' "$(style_error "$*")" >&2
}

log_warn() {
  printf '%s\n' "$(style_warn "$*")" >&2
}

warn_validation() {
  validation_warning_count=$((validation_warning_count + 1))
  log_warn "$*"
}

log_status() {
  if [[ "$verbosity" != "silent" ]]; then
    printf '%s\n' "$*"
  fi
}

spinner_enabled() {
  [[ "$verbosity" != "silent" && -t 1 ]]
}

run_with_spinner() {
  local label="$1"
  shift
  local log_file="$tmp_dir/spinner-${RANDOM}.log"
  local frames='|/-\'
  local frame_index=0
  local pid status=0

  if ! spinner_enabled; then
    "$@"
    return "$?"
  fi

  (
    "$@"
  ) >"$log_file" 2>&1 &
  pid=$!

  while kill -0 "$pid" 2>/dev/null; do
    printf '\r%s %s' "$(style_accent "${frames:frame_index:1}")" "$(style_muted "$label")"
    frame_index=$(( (frame_index + 1) % 4 ))
    sleep 0.1
  done

  wait "$pid"
  status=$?

  printf '\r\033[K'

  if (( status != 0 )); then
    cat "$log_file" >&2
    rm -f "$log_file"
    return "$status"
  fi

  if [[ "$verbosity" == "verbose" && -s "$log_file" ]]; then
    cat "$log_file"
  fi

  rm -f "$log_file"
}

# ---------------------------------------------------------------------------
# ImageMagick rendering helpers
# ---------------------------------------------------------------------------

# Sets _first_nonempty_result instead of printing to stdout to avoid subshell fork.
first_nonempty() {
  local value
  for value in "$@"; do
    if [[ -n "$value" ]]; then
      _first_nonempty_result="$value"
      return 0
    fi
  done
  _first_nonempty_result=""
}

# Sets _treatment_value_result instead of printing to stdout to avoid subshell fork.
treatment_value() {
  local key="$1"
  local field="$2"
  if [[ -z "$key" ]]; then
    _treatment_value_result=""
    return 0
  fi

  case "$field" in
    brightness)
      _treatment_value_result="${treatment_brightness[$key]:-}"
      ;;
    saturation)
      _treatment_value_result="${treatment_saturation[$key]:-}"
      ;;
    *)
      echo "unknown treatment field: $field" >&2
      exit 1
      ;;
  esac
}

resolve_background() {
  local scene_idx="$1"
  local style="$2"
  local a="$3"
  local b="$4"

  if [[ "$bg_style_override" != "default" ]]; then
    if [[ "$bg_style_override" == "random" ]]; then
      local styles=(solid vertical diagonal radial)
      style="${styles[$((RANDOM % ${#styles[@]}))]}"
    else
      style="$bg_style_override"
    fi
  elif [[ "$bg_mode" == "random" ]]; then
    local styles=(solid vertical diagonal radial)
    style="${styles[$((RANDOM % ${#styles[@]}))]}"
  fi

  printf '%s|%s|%s\n' "$style" "$a" "$b"
}

declare -a resolved_backgrounds=()
declare -A source_use_count=()
declare -A source_hero_use_count=()
declare -A source_last_scene=()

prepare_backgrounds() {
  local i background bg_style bg_a bg_b
  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    background="${scene_backgrounds[$i]}"
    IFS='|' read -r bg_style bg_a bg_b <<< "$background"
    resolved_backgrounds[$i]="$(resolve_background "$i" "$bg_style" "$bg_a" "$bg_b")"
    log_verbose "$(style_muted "Resolved background for") $(style_scene "${wallpaper_names[$i]}")$(style_muted ":") $(style_accent "${resolved_backgrounds[$i]}")"
  done
}

# Treatment args are folded directly into the magick pipeline; no second pass.
append_gradient_ops() {
  local style="$1"
  local a="$2"
  local b="${3:-$2}"
  local brightness="$4"
  local saturation="$5"
  local target_name="$6"
  declare -n target="$target_name"

  case "$style" in
    solid)
      target+=(
        -size "${canvas_w}x${canvas_h}" "xc:$a"
        -channel RGB -evaluate multiply "$brightness" +channel
        -modulate 100,"$saturation",100
      )
      ;;
    vertical)
      target+=(
        -size "${canvas_w}x${canvas_h}" xc:none
        -sparse-color bilinear "0,0 $a 0,${canvas_h} $b"
        -channel RGB -evaluate multiply "$brightness" +channel
        -modulate 100,"$saturation",100
      )
      ;;
    diagonal)
      target+=(
        -size "${canvas_w}x${canvas_h}" xc:none
        -sparse-color bilinear "0,0 $a ${canvas_w},${canvas_h} $b"
        -channel RGB -evaluate multiply "$brightness" +channel
        -modulate 100,"$saturation",100
      )
      ;;
    radial)
      target+=(
        -size "${canvas_w}x${canvas_h}" "radial-gradient:${a}-${b}"
        -channel RGB -evaluate multiply "$brightness" +channel
        -modulate 100,"$saturation",100
      )
      ;;
    *)
      echo "unknown background style: $style" >&2
      exit 1
      ;;
  esac
}

append_bg_fit_ops() {
  local fit="$1"
  local target_name="$2"
  declare -n target="$target_name"

  case "$fit" in
    fill)
      target+=(
        -resize "${canvas_w}x${canvas_h}^"
        -gravity center
        -extent "${canvas_w}x${canvas_h}"
      )
      ;;
    fit)
      target+=(
        -resize "${canvas_w}x${canvas_h}"
        -gravity center
        -background black
        -extent "${canvas_w}x${canvas_h}"
      )
      ;;
    stretch)
      target+=(-resize "${canvas_w}x${canvas_h}!")
      ;;
    *)
      echo "unknown background image fit: $fit" >&2
      exit 1
      ;;
  esac
}

build_gradient_layer() {
  local style="$1"
  local a="$2"
  local b="${3:-$2}"
  local out="$4"
  local brightness="$5"
  local saturation="$6"
  local -a gradient_ops=()

  append_gradient_ops "$style" "$a" "$b" "$brightness" "$saturation" gradient_ops
  "${IM[@]}" "${gradient_ops[@]}" "$out"
}

# Render the background layer for a scene to $out.
# When no bg_image is set, emits a plain gradient. When a bg_image is set, the
# image is resized/fit, blurred, colorized, and vignetted, then blended with the
# gradient wash using the specified compose mode and wash opacity. Blend modes:
#   over       — gradient is painted on top of the image with alpha opacity
#   multiply/overlay/soft-light/screen/hard-light — gradient blended via
#                ImageMagick compose, crossfaded at wash_opacity vs (1-wash_opacity)
build_bg() {
  local style="$1"
  local a="$2"
  local b="${3:-$2}"
  local out="$4"
  local brightness="$5"
  local saturation="$6"
  local img_source="${7:-}"
  local img_fit="${8:-fill}"
  local img_blur="${9:-0}"
  local img_brightness="${10:-1.0}"
  local img_saturation="${11:-100}"
  local img_colorize="${12:-}"
  local img_colorize_amount="${13:-30}"
  local img_vignette="${14:-0}"
  local img_wash_blend="${15:-over}"
  local img_wash_opacity="${16:-0}"
  local compose_op
  local wash_opacity_pct="0"
  local base_opacity_pct="100"
  local -a image_ops=()
  local -a gradient_ops=()
  local -a cmd=("${IM[@]}")

  append_gradient_ops "$style" "$a" "$b" "$brightness" "$saturation" gradient_ops

  if [[ -z "$img_source" ]]; then
    "${IM[@]}" "${gradient_ops[@]}" "$out"
    return 0
  fi

  if [[ "$img_wash_blend" == "over" ]] && number_between_inclusive "$img_wash_opacity" "1" "1"; then
    "${IM[@]}" "${gradient_ops[@]}" "$out"
    return 0
  fi

  append_bg_fit_ops "$img_fit" image_ops

  if number_gt "$img_blur" "0"; then
    image_ops+=(-gaussian-blur "0x${img_blur}")
  fi

  image_ops+=(
    -channel RGB -evaluate multiply "$img_brightness" +channel
    -modulate 100,"$img_saturation",100
  )

  if [[ -n "$img_colorize" ]] && number_gt "$img_colorize_amount" "0"; then
    image_ops+=(-fill "$img_colorize" -colorize "$img_colorize_amount")
  fi

  if number_gt "$img_vignette" "0"; then
    image_ops+=(
      "("
      -size "${canvas_w}x${canvas_h}" radial-gradient:none-black
      -channel A -evaluate multiply "$img_vignette" +channel
      ")"
      -compose multiply -composite
    )
  fi

  cmd+=("$img_source" "${image_ops[@]}" -write mpr:bgimg +delete)

  if number_gt "$img_wash_opacity" "0"; then
    if [[ "$img_wash_blend" == "over" ]]; then
      cmd+=("${gradient_ops[@]}" -alpha set -channel A -evaluate multiply "$img_wash_opacity" +channel -write mpr:bgwash +delete)
      cmd+=(mpr:bgimg mpr:bgwash -compose Over -composite "$out")
    else
      compose_op="$(compose_mode "$img_wash_blend")"
      wash_opacity_pct="$(awk -v value="$img_wash_opacity" 'BEGIN { printf "%.6f", value * 100 }')"
      base_opacity_pct="$(awk -v value="$img_wash_opacity" 'BEGIN { printf "%.6f", (1 - value) * 100 }')"
      cmd+=("${gradient_ops[@]}" -write mpr:bggrad +delete)
      cmd+=(mpr:bgimg mpr:bggrad -compose "$compose_op" -composite -write mpr:bgblended +delete)
      cmd+=(mpr:bgimg mpr:bgblended -define compose:args="${wash_opacity_pct},${base_opacity_pct}" -compose Blend -composite "$out")
    fi
  else
    cmd+=(mpr:bgimg "$out")
  fi

  "${cmd[@]}"
}

# Sets _safe_x and _safe_y instead of printing to avoid subshell fork.
# Uses _panel_dims cache populated by make_panel to avoid re-running identify.
safe_xy() {
  local panel="$1"
  local wanted_x="$2"
  local wanted_y="$3"
  local w h

  if [[ -n "${_panel_dims[$panel]:-}" ]]; then
    read -r w h <<< "${_panel_dims[$panel]}"
  else
    read -r w h < <(identify -format '%w %h' "$panel")
  fi

  local max_x=$((canvas_w - margin - w))
  local max_y=$((canvas_h - margin - h))
  _safe_x="$wanted_x"
  _safe_y="$wanted_y"

  if (( _safe_x < margin )); then _safe_x=$margin; fi
  if (( _safe_y < margin )); then _safe_y=$margin; fi
  if (( _safe_x > max_x )); then _safe_x=$max_x; fi
  if (( _safe_y > max_y )); then _safe_y=$max_y; fi
}

# Treatment args are folded into the pipeline; no second magick pass.
# Panel dims are cached in _panel_dims after creation so safe_xy skips identify.
make_panel() {
  local layer="$1"
  local source="$2"
  local max_w="$3"
  local max_h="$4"
  local rotate="$5"
  local out="$6"
  local brightness="$7"
  local saturation="$8"
  local panel_shadow_style="$9"
  local shadow_color shadow_spec

  if [[ "$layer" == "mid" ]]; then
    if [[ "$panel_shadow_style" == "hard" ]]; then
      "${IM[@]}" "$source" \
        -resize "${max_w}x${max_h}^" \
        -gravity center \
        -extent "${max_w}x${max_h}" \
        -bordercolor "$frame" \
        -border 12 \
        -background none -rotate "$rotate" \
        -channel RGB -evaluate multiply "$brightness" +channel \
        -modulate 100,"$saturation",100 \
        "$out"
    else
      shadow_color="$mid_shadow"
      shadow_spec="28x6+0+5"
      "${IM[@]}" "$source" \
        -resize "${max_w}x${max_h}^" \
        -gravity center \
        -extent "${max_w}x${max_h}" \
        -bordercolor "$frame" \
        -border 12 \
        "(" +clone -background "$shadow_color" -shadow "$shadow_spec" ")" \
        +swap -background none -layers merge +repage \
        -background none -rotate "$rotate" \
        -channel RGB -evaluate multiply "$brightness" +channel \
        -modulate 100,"$saturation",100 \
        "$out"
    fi
  else
    if [[ "$panel_shadow_style" == "hard" ]]; then
      "${IM[@]}" "$source" \
        -resize "${max_w}x${max_h}" \
        -bordercolor "$frame" \
        -border 18 \
        -background none -rotate "$rotate" \
        -channel RGB -evaluate multiply "$brightness" +channel \
        -modulate 100,"$saturation",100 \
        "$out"
    else
      shadow_color="$hero_shadow"
      shadow_spec="72x16+0+10"
      "${IM[@]}" "$source" \
        -resize "${max_w}x${max_h}" \
        -bordercolor "$frame" \
        -border 18 \
        "(" +clone -background "$shadow_color" -shadow "$shadow_spec" ")" \
        +swap -background none -layers merge +repage \
        -background none -rotate "$rotate" \
        -channel RGB -evaluate multiply "$brightness" +channel \
        -modulate 100,"$saturation",100 \
        "$out"
    fi
  fi

  _panel_dims["$out"]="$(identify -format '%w %h' "$out")"
}

make_text_panel() {
  local text="$1"
  local mode="$2"
  local font="$3"
  local fill="$4"
  local stroke_color="$5"
  local stroke_width="$6"
  local point_size="$7"
  local kerning="$8"
  local interline_spacing="$9"
  local opacity="${10}"
  local gravity="${11}"
  local width="${12}"
  local height="${13}"
  local rotate="${14}"
  local out="${15}"
  local text_file="$tmp_dir/text-$(basename "$out").txt"
  local size_spec=""
  local render_mode="$mode"
  local -a cmd=("${IM[@]}")

  printf '%s' "$text" > "$text_file"

  [[ -z "$render_mode" ]] && render_mode="label"
  [[ -z "$fill" ]] && fill="$frame"
  [[ -z "$point_size" ]] && point_size="120"
  [[ -z "$gravity" ]] && gravity="northwest"

  if [[ -n "$width" || -n "$height" ]]; then
    size_spec="${width}x${height}"
    cmd+=(-size "$size_spec")
  fi

  cmd+=(
    -background none
    -fill "$fill"
    -stroke none
    -gravity "$gravity"
    -pointsize "$point_size"
  )

  if [[ -n "$font" ]]; then
    cmd+=(-font "$font")
  fi

  if [[ -n "$kerning" ]]; then
    cmd+=(-kerning "$kerning")
  fi

  if [[ -n "$interline_spacing" ]]; then
    cmd+=(-interline-spacing "$interline_spacing")
  fi

  if [[ -n "$stroke_width" ]] && number_gt "$stroke_width" "0"; then
    cmd+=(-stroke "${stroke_color:-#000000}" -strokewidth "$stroke_width")
  fi

  case "$render_mode" in
    label)
      cmd+=("label:@${text_file}")
      ;;
    caption)
      cmd+=("caption:@${text_file}")
      ;;
    *)
      log_error "unknown text render mode: $render_mode"
      exit 1
      ;;
  esac

  if number_between_inclusive "$opacity" "0" "0.999999"; then
    cmd+=(-alpha set -channel A -evaluate multiply "$opacity" +channel)
  fi

  if [[ "$rotate" != "0" ]]; then
    cmd+=(-background none -rotate "$rotate")
  fi

  cmd+=("$out")
  "${cmd[@]}"
  _panel_dims["$out"]="$(identify -format '%w %h' "$out")"
}

# ---------------------------------------------------------------------------
# Image source allocation
# ---------------------------------------------------------------------------

load_sources() {
  mapfile -t all_sources < <(find "$src_dir" -maxdepth 1 -type f -printf '%f\n' | sort)
  if ((${#all_sources[@]} < 12)); then
    echo "need at least 12 source images in $src_dir" >&2
    exit 1
  fi
  all_sources_set=()
  local s
  for s in "${all_sources[@]}"; do
    all_sources_set["$s"]=1
  done
  log_verbose "$(style_muted "Loaded") $(style_accent "${#all_sources[@]}") $(style_muted "source images from") $(style_path "$src_dir")"
}

join_by() {
  local sep="$1"
  shift || true
  local first=1
  local item
  for item in "$@"; do
    if (( first )); then
      printf '%s' "$item"
      first=0
    else
      printf '%s%s' "$sep" "$item"
    fi
  done
}

contains_in_array() {
  local needle="$1"
  shift
  local item
  for item in "$@"; do
    [[ "$item" == "$needle" ]] && return 0
  done
  return 1
}

init_source_usage() {
  local source
  source_use_count=()
  source_hero_use_count=()
  source_last_scene=()
  for source in "${all_sources[@]}"; do
    source_use_count["$source"]=0
    source_hero_use_count["$source"]=0
    source_last_scene["$source"]=-1
  done
}

eligible_for_refs() {
  local candidate="$1"
  shift
  local ref_name
  for ref_name in "$@"; do
    [[ -z "$ref_name" ]] && continue
    if contains_in_ref "$ref_name" "$candidate"; then
      return 1
    fi
  done
  return 0
}

# Pick the best available source image for a slot, given exclusion lists.
# Iterates the full source pool starting at start_idx, skipping any filename
# already present in the passed ref lists (typically the scene's hero and/or mid
# lists). Among eligible candidates, prefers: lowest hero-use count first, then
# lowest total-use count, then least recently used scene index. Prints the chosen
# filename and returns 0, or returns 1 if all candidates are excluded.
select_preferred_source() {
  local layer="$1"
  local scene_idx="$2"
  local start_idx="$3"
  shift 3
  local total="${#all_sources[@]}"
  local best_candidate=""
  local best_hero_count=-1
  local best_total_count=-1
  local best_last_scene=999999
  local offset idx candidate hero_count total_count last_scene

  for ((offset=0; offset<total; offset++)); do
    idx=$(( (start_idx + offset) % total ))
    candidate="${all_sources[$idx]}"
    if ! eligible_for_refs "$candidate" "$@"; then
      continue
    fi

    hero_count="${source_hero_use_count[$candidate]:-0}"
    total_count="${source_use_count[$candidate]:-0}"
    last_scene="${source_last_scene[$candidate]:--1}"
    if [[ -z "$best_candidate" \
      || hero_count -lt best_hero_count \
      || ( hero_count -eq best_hero_count && total_count -lt best_total_count ) \
      || ( hero_count -eq best_hero_count && total_count -eq best_total_count && last_scene -lt best_last_scene ) ]]; then
      best_candidate="$candidate"
      best_hero_count="$hero_count"
      best_total_count="$total_count"
      best_last_scene="$last_scene"
      if (( hero_count == 0 && total_count == 0 )); then
        break
      fi
    fi
  done

  if [[ -z "$best_candidate" ]]; then
    return 1
  fi

  printf '%s\n' "$best_candidate"
}

record_source_use() {
  local source="$1"
  local layer="$2"
  local scene_idx="$3"
  source_use_count["$source"]=$(( ${source_use_count["$source"]:-0} + 1 ))
  source_last_scene["$source"]="$scene_idx"
  if [[ "$layer" == "hero" ]]; then
    source_hero_use_count["$source"]=$(( ${source_hero_use_count["$source"]:-0} + 1 ))
  fi
}

init_scene_refs() {
  local i
  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    unset "hero_lists_$i" "mid_lists_$i" "hero_declared_lists_$i" "mid_declared_lists_$i"
    declare -g -a "hero_lists_$i=()"
    declare -g -a "mid_lists_$i=()"
    declare -g -a "hero_declared_lists_$i=()"
    declare -g -a "mid_declared_lists_$i=()"
  done
}

hero_list_ref() {
  printf 'hero_lists_%s\n' "$1"
}

mid_list_ref() {
  printf 'mid_lists_%s\n' "$1"
}

hero_declared_ref() {
  printf 'hero_declared_lists_%s\n' "$1"
}

mid_declared_ref() {
  printf 'mid_declared_lists_%s\n' "$1"
}

append_ref() {
  local ref_name="$1"
  local value="$2"
  declare -n ref="$ref_name"
  ref+=("$value")
}

get_ref_items() {
  local ref_name="$1"
  declare -n ref="$ref_name"
  if ((${#ref[@]} == 0)); then
    return 0
  fi
  printf '%s\n' "${ref[@]}"
}

ref_len() {
  local ref_name="$1"
  declare -n ref="$ref_name"
  printf '%s\n' "${#ref[@]}"
}

contains_in_ref() {
  local ref_name="$1"
  local needle="$2"
  declare -n ref="$ref_name"
  local item
  for item in "${ref[@]}"; do
    [[ "$item" == "$needle" ]] && return 0
  done
  return 1
}

ref_join() {
  local ref_name="$1"
  local sep="$2"
  declare -n ref="$ref_name"
  join_by "$sep" "${ref[@]}"
}

ref_tail_join() {
  local ref_name="$1"
  local offset="$2"
  local sep="$3"
  declare -n ref="$ref_name"
  if (( offset >= ${#ref[@]} )); then
    printf '\n'
    return 0
  fi
  join_by "$sep" "${ref[@]:$offset}"
}

ref_head_join() {
  local ref_name="$1"
  local count="$2"
  local sep="$3"
  declare -n ref="$ref_name"
  if (( count <= 0 || ${#ref[@]} == 0 )); then
    printf '\n'
    return 0
  fi
  if (( count > ${#ref[@]} )); then
    count="${#ref[@]}"
  fi
  join_by "$sep" "${ref[@]:0:$count}"
}

# ---------------------------------------------------------------------------
# Declared image loading and auto-allocation
# ---------------------------------------------------------------------------

# Previously 2×N yq calls; now 2 total across all scenes.
load_declared_images() {
  local i idx img

  scene_declared_hero_counts=()
  scene_declared_mid_counts=()
  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    scene_declared_hero_counts[$i]=0
    scene_declared_mid_counts[$i]=0
  done

  while IFS=$'\t' read -r idx img; do
    append_ref "hero_declared_lists_${idx}" "$img"
    scene_declared_hero_counts[$idx]=$(( ${scene_declared_hero_counts[$idx]:-0} + 1 ))
  done < <(yq -r '.scenes | to_entries[] | .key as $i | (.value.hero_images // [])[] | "\($i)\t\(.)"' "$scenes_file")

  while IFS=$'\t' read -r idx img; do
    append_ref "mid_declared_lists_${idx}" "$img"
    scene_declared_mid_counts[$idx]=$(( ${scene_declared_mid_counts[$idx]:-0} + 1 ))
  done < <(yq -r '.scenes | to_entries[] | .key as $i | (.value.mid_images // [])[] | "\($i)\t\(.)"' "$scenes_file")
}

# Slot counts come from cached array; source validation uses O(1) associative set.
validate_declared_images() {
  local i item
  local -a hero_items=() mid_items=()
  local -A seen=()

  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    local expected_hero_count="${scene_hero_slot_counts[$i]:-0}"
    local expected_mid_count="${scene_mid_slot_counts[$i]:-0}"
    local hero_ref="$(hero_declared_ref "$i")"
    local mid_ref="$(mid_declared_ref "$i")"
    mapfile -t hero_items < <(get_ref_items "$hero_ref")
    mapfile -t mid_items < <(get_ref_items "$mid_ref")

    if ((${#hero_items[@]} > expected_hero_count)); then
      echo "declared hero_images exceed hero slots for ${wallpaper_names[$i]}" >&2
      exit 1
    fi

    if ((${#mid_items[@]} > expected_mid_count)); then
      echo "declared mid_images exceed mid slots for ${wallpaper_names[$i]}" >&2
      exit 1
    fi

    seen=()
    for item in "${hero_items[@]}"; do
      if [[ -z "${all_sources_set[$item]:-}" ]]; then
        echo "declared hero image not found for ${wallpaper_names[$i]}: $item" >&2
        exit 1
      fi
      if [[ -n "${seen[$item]:-}" ]]; then
        echo "duplicate declared hero image in ${wallpaper_names[$i]}: $item" >&2
        exit 1
      fi
      seen["$item"]=1
    done

    seen=()
    for item in "${mid_items[@]}"; do
      if [[ -z "${all_sources_set[$item]:-}" ]]; then
        echo "declared mid image not found for ${wallpaper_names[$i]}: $item" >&2
        exit 1
      fi
      if [[ -n "${seen[$item]:-}" ]]; then
        echo "duplicate declared mid image in ${wallpaper_names[$i]}: $item" >&2
        exit 1
      fi
      seen["$item"]=1
    done

    for item in "${hero_items[@]}"; do
      if contains_in_array "$item" "${mid_items[@]}"; then
        echo "declared mid_images overlap declared hero_images in ${wallpaper_names[$i]}: $item" >&2
        exit 1
      fi
    done

    local bg_image_source
    bg_image_source="${scene_bg_images[$i]:-}"
    if [[ -n "$bg_image_source" ]]; then
      bg_image_source="${bg_image_source%%|*}"
      if [[ -z "${all_sources_set[$bg_image_source]:-}" ]]; then
        echo "declared bg_image source not found for ${wallpaper_names[$i]}: $bg_image_source" >&2
        exit 1
      fi
    fi
  done
}

seed_declared_images() {
  local scene_idx="$1"
  local layer="$2"
  local declared_ref target_ref item

  case "$layer" in
    hero)
      declared_ref="$(hero_declared_ref "$scene_idx")"
      target_ref="$(hero_list_ref "$scene_idx")"
      ;;
    mid)
      declared_ref="$(mid_declared_ref "$scene_idx")"
      target_ref="$(mid_list_ref "$scene_idx")"
      ;;
    *)
      echo "unknown declared image layer: $layer" >&2
      exit 1
      ;;
  esac

  while IFS= read -r item; do
    [[ -z "$item" ]] && continue
    append_ref "$target_ref" "$item"
    record_source_use "$item" "$layer" "$scene_idx"
  done < <(get_ref_items "$declared_ref")
}

# target_count read from cached slot counts; no yq or wc invocation.
assign_scene_heroes() {
  local scene_idx="$1"
  local total="${#all_sources[@]}"
  local ref_name mid_declared_ref target_count slot start_idx candidate
  ref_name="$(hero_list_ref "$scene_idx")"
  mid_declared_ref="$(mid_declared_ref "$scene_idx")"
  target_count="${scene_hero_slot_counts[$scene_idx]:-0}"
  seed_declared_images "$scene_idx" hero

  for ((slot=$(ref_len "$ref_name"); slot<target_count; slot++)); do
    start_idx=$(( (slot * 7 + scene_idx * 4 + scene_idx / 2) % total ))
    if ! candidate="$(select_preferred_source "hero" "$scene_idx" "$start_idx" "$ref_name" "$mid_declared_ref")"; then
      echo "unable to assign hero source within wallpaper ${wallpaper_names[$scene_idx]}" >&2
      exit 1
    fi
    append_ref "$ref_name" "$candidate"
    record_source_use "$candidate" "hero" "$scene_idx"
  done

  log_verbose "$(style_muted "Assigned hero image set for") $(style_scene "${wallpaper_names[$scene_idx]}")"
}

# target_count read from cached slot counts; no yq or wc invocation.
assign_scene_midgrounds() {
  local scene_idx="$1"
  local target_count idx candidate ref_name hero_ref slot

  ref_name="$(mid_list_ref "$scene_idx")"
  hero_ref="$(hero_list_ref "$scene_idx")"
  target_count="${scene_mid_slot_counts[$scene_idx]:-0}"
  idx=$(( scene_idx * 3 ))
  seed_declared_images "$scene_idx" mid

  for ((slot=$(ref_len "$ref_name"); slot<target_count; slot++)); do
    if ! candidate="$(select_preferred_source "mid" "$scene_idx" "$(( idx % ${#all_sources[@]} ))" "$hero_ref" "$ref_name")"; then
      echo "unable to assign midground set for ${wallpaper_names[$scene_idx]}" >&2
      exit 1
    fi
    append_ref "$ref_name" "$candidate"
    record_source_use "$candidate" "mid" "$scene_idx"
    idx=$((idx + 2))
  done

  log_verbose "$(style_muted "Assigned midground image set for") $(style_scene "${wallpaper_names[$scene_idx]}")"
}

assign_sources_by_scene() {
  local scene_idx
  for ((scene_idx=0; scene_idx<${#wallpaper_names[@]}; scene_idx++)); do
    assign_scene_heroes "$scene_idx"
    assign_scene_midgrounds "$scene_idx"
  done
}

# Slot counts read from cache; no yq or wc invocation.
validate_assignments() {
  local i j hero_ref mid_ref hero_sig expected_hero_count expected_mid_count
  local -A seen_sig=()

  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    hero_ref="$(hero_list_ref "$i")"
    mid_ref="$(mid_list_ref "$i")"
    mapfile -t hero_items < <(get_ref_items "$hero_ref")
    mapfile -t mid_items < <(get_ref_items "$mid_ref")

    expected_hero_count="${scene_hero_slot_counts[$i]:-0}"
    if ((${#hero_items[@]} != expected_hero_count)); then
      echo "expected $expected_hero_count heroes for ${wallpaper_names[$i]}, found ${#hero_items[@]}" >&2
      exit 1
    fi

    expected_mid_count="${scene_mid_slot_counts[$i]:-0}"
    if ((${#mid_items[@]} != expected_mid_count)); then
      echo "expected $expected_mid_count midgrounds for ${wallpaper_names[$i]}, found ${#mid_items[@]}" >&2
      exit 1
    fi

    hero_sig="$(join_by '|' "${hero_items[@]}")"
    if [[ -n "${seen_sig[$hero_sig]:-}" ]]; then
      echo "duplicate hero set between ${wallpaper_names[$i]} and ${seen_sig[$hero_sig]}" >&2
      exit 1
    fi
    seen_sig["$hero_sig"]="${wallpaper_names[$i]}"

    for j in "${hero_items[@]}"; do
      if contains_in_array "$j" "${mid_items[@]}"; then
        echo "midground uses hero source $j in ${wallpaper_names[$i]}" >&2
        exit 1
      fi
    done
  done
}

# ---------------------------------------------------------------------------
# Rendering and output
# ---------------------------------------------------------------------------

# Write a human-readable record of this build alongside the output JPGs:
# resolution, source dir, all per-scene source assignments (declared vs selected),
# and background/treatment settings. Useful for auditing why a scene looks the way
# it does without rerunning the build.
write_build_report() {
  : > "$build_report"
  {
    printf 'Output resolution: %s\n' "$output_resolution"
    printf 'Canvas size: %sx%s\n' "$canvas_w" "$canvas_h"
    printf 'Source dir: %s\n' "$src_dir"
    printf 'Output dir: %s\n' "$out_dir"
    printf 'Available sources: %s\n' "${#all_sources[@]}"
    printf 'BG mode: %s\n' "$bg_mode"
    printf 'BG style override: %s\n' "$bg_style_override"
    printf 'BG treatment: brightness=%s saturation=%s\n' "$bg_brightness" "$bg_saturation"
    printf 'BG image defaults: blur=%s brightness=%s saturation=%s vignette=%s wash_blend=%s wash_opacity=%s\n' \
      "$bg_image_blur" "$bg_image_brightness" "$bg_image_saturation" "$bg_image_vignette" "$bg_image_wash_blend" "$bg_image_wash_opacity"
    printf 'MID treatment: brightness=%s saturation=%s\n' "$mid_brightness" "$mid_saturation"
    printf 'FG treatment: brightness=%s saturation=%s\n' "$fg_brightness" "$fg_saturation"
    printf 'Shadow style: %s\n' "$shadow_style"
    printf 'Note: This build guarantees unique hero sets per wallpaper and no hero/midground overlap within a wallpaper. Sources are assigned scene-by-scene; hero reuse is deferred until eligible hero candidates are exhausted, and post-hero reuse is deprioritized until lower-use alternatives are spent.\n'
  } >> "$build_report"

  local i hero_ref mid_ref hero_declared_count mid_declared_count
  for ((i=0; i<${#wallpaper_names[@]}; i++)); do
    hero_ref="$(hero_list_ref "$i")"
    mid_ref="$(mid_list_ref "$i")"
    hero_declared_count="${scene_declared_hero_counts[$i]:-0}"
    mid_declared_count="${scene_declared_mid_counts[$i]:-0}"
    {
      printf '\n[%s]\n' "${wallpaper_names[$i]}"
      printf 'layout=%s\n' "${scene_layouts[$i]}"
      printf 'background=%s\n' "${resolved_backgrounds[$i]}"
      if [[ -n "${scene_bg_images[$i]:-}" ]]; then
        printf 'bg_image=%s\n' "${scene_bg_images[$i]}"
      else
        printf 'bg_image=none\n'
      fi
      printf 'heroes=%s\n' "$(ref_join "$hero_ref" ', ')"
      printf 'heroes_declared=%s\n' "$(ref_head_join "$hero_ref" "$hero_declared_count" ', ')"
      printf 'heroes_selected=%s\n' "$(ref_tail_join "$hero_ref" "$hero_declared_count" ', ')"
      printf 'midground=%s\n' "$(ref_join "$mid_ref" ', ')"
      printf 'midground_declared=%s\n' "$(ref_head_join "$mid_ref" "$mid_declared_count" ', ')"
      printf 'midground_selected=%s\n' "$(ref_tail_join "$mid_ref" "$mid_declared_count" ', ')"
    } >> "$build_report"
  done

  log_verbose "$(style_success "Wrote build report to") $(style_path "$build_report")"
}

# All panel composites are accumulated into a single magick command per scene,
# replacing N per-panel canvas read-write cycles with one final composite pass.
# treatment_value and first_nonempty write to globals; safe_xy writes _safe_x/_safe_y.
render_scene_body() {
  local scene_idx="$1"
  local name="${wallpaper_names[$scene_idx]}"
  local background="${resolved_backgrounds[$scene_idx]}"
  local bg_style bg_a bg_b
  local bg_scene_treatment_key mid_scene_treatment_key fg_scene_treatment_key
  local bg_scene_brightness bg_scene_saturation
  local mid_scene_brightness mid_scene_saturation
  local fg_scene_brightness fg_scene_saturation
  local scene_shadow_style effective_shadow_style
  local effective_bg_brightness effective_bg_saturation
  local bg_image_spec img_source img_fit img_blur img_brightness img_saturation
  local img_colorize img_colorize_amount img_vignette img_wash_blend img_wash_opacity
  local bg_image_path=""
  local effective_img_fit effective_img_blur effective_img_brightness effective_img_saturation
  local effective_img_colorize effective_img_colorize_amount effective_img_vignette
  local effective_img_wash_blend effective_img_wash_opacity

  IFS='|' read -r bg_style bg_a bg_b <<< "$background"
  bg_scene_treatment_key="${scene_bg_treatment_keys[$scene_idx]}"
  mid_scene_treatment_key="${scene_mid_treatment_keys[$scene_idx]}"
  fg_scene_treatment_key="${scene_fg_treatment_keys[$scene_idx]}"
  scene_shadow_style="${scene_shadow_styles[$scene_idx]}"

  treatment_value "$bg_scene_treatment_key" brightness; bg_scene_brightness="$_treatment_value_result"
  treatment_value "$bg_scene_treatment_key" saturation; bg_scene_saturation="$_treatment_value_result"
  treatment_value "$mid_scene_treatment_key" brightness; mid_scene_brightness="$_treatment_value_result"
  treatment_value "$mid_scene_treatment_key" saturation; mid_scene_saturation="$_treatment_value_result"
  treatment_value "$fg_scene_treatment_key" brightness; fg_scene_brightness="$_treatment_value_result"
  treatment_value "$fg_scene_treatment_key" saturation; fg_scene_saturation="$_treatment_value_result"

  first_nonempty "$bg_scene_brightness" "$bg_brightness"; effective_bg_brightness="$_first_nonempty_result"
  first_nonempty "$bg_scene_saturation" "$bg_saturation"; effective_bg_saturation="$_first_nonempty_result"
  first_nonempty "$scene_shadow_style" "$shadow_style"; effective_shadow_style="$_first_nonempty_result"
  bg_image_spec="${scene_bg_images[$scene_idx]:-}"
  if [[ -n "$bg_image_spec" ]]; then
    IFS='|' read -r img_source img_fit img_blur img_brightness img_saturation \
      img_colorize img_colorize_amount img_vignette img_wash_blend img_wash_opacity <<< "$bg_image_spec"
  else
    img_source=""
    img_fit=""
    img_blur=""
    img_brightness=""
    img_saturation=""
    img_colorize=""
    img_colorize_amount=""
    img_vignette=""
    img_wash_blend=""
    img_wash_opacity=""
  fi

  first_nonempty "$img_fit" "fill"; effective_img_fit="$_first_nonempty_result"
  first_nonempty "$img_blur" "$bg_image_blur"; effective_img_blur="$_first_nonempty_result"
  first_nonempty "$img_brightness" "$bg_image_brightness"; effective_img_brightness="$_first_nonempty_result"
  first_nonempty "$img_saturation" "$bg_image_saturation"; effective_img_saturation="$_first_nonempty_result"
  effective_img_colorize="$img_colorize"
  first_nonempty "$img_colorize_amount" "30"; effective_img_colorize_amount="$_first_nonempty_result"
  first_nonempty "$img_vignette" "$bg_image_vignette"; effective_img_vignette="$_first_nonempty_result"
  first_nonempty "$img_wash_blend" "$bg_image_wash_blend"; effective_img_wash_blend="$_first_nonempty_result"
  first_nonempty "$img_wash_opacity" "$bg_image_wash_opacity"; effective_img_wash_opacity="$_first_nonempty_result"

  local canvas="$tmp_dir/${name}.png"
  log_verbose "  $(style_muted "background:") $(style_accent "${resolved_backgrounds[$scene_idx]}")"
  log_verbose "  $(style_muted "bg treatment:") brightness=$(style_accent "${effective_bg_brightness}") saturation=$(style_accent "${effective_bg_saturation}")"
  if [[ -n "$img_source" ]]; then
    bg_image_path="$(src "$img_source")"
    log_verbose "  $(style_muted "bg image:") source=$(style_path "${img_source}") fit=$(style_accent "${effective_img_fit}") blur=$(style_accent "${effective_img_blur}") brightness=$(style_accent "${effective_img_brightness}") saturation=$(style_accent "${effective_img_saturation}") colorize=$(style_accent "${effective_img_colorize:-none}") colorize_amount=$(style_accent "${effective_img_colorize_amount}") vignette=$(style_accent "${effective_img_vignette}") wash_blend=$(style_accent "${effective_img_wash_blend}") wash_opacity=$(style_accent "${effective_img_wash_opacity}")"
  fi
  log_verbose "  $(style_muted "shadow style:") $(style_accent "${effective_shadow_style}")"
  build_bg "$bg_style" "$bg_a" "$bg_b" "$canvas" "$effective_bg_brightness" "$effective_bg_saturation" \
    "$bg_image_path" "$effective_img_fit" "$effective_img_blur" "$effective_img_brightness" "$effective_img_saturation" \
    "$effective_img_colorize" "$effective_img_colorize_amount" "$effective_img_vignette" "$effective_img_wash_blend" "$effective_img_wash_opacity"

  local hero_ref mid_ref
  hero_ref="$(hero_list_ref "$scene_idx")"
  mid_ref="$(mid_list_ref "$scene_idx")"
  mapfile -t hero_items < <(get_ref_items "$hero_ref")
  mapfile -t mid_items < <(get_ref_items "$mid_ref")

  local -a composite_args=()
  local index=0 max_w max_h rotate x y slot_treatment_key source panel
  local scaled_max_w scaled_max_h scaled_x scaled_y
  local effective_mid_brightness effective_mid_saturation
  local slot_brightness slot_saturation
  local geometry

  while IFS='|' read -r max_w max_h rotate x y slot_treatment_key; do
    source="$(src "${mid_items[$index]}")"
    if [[ ! -f "$source" ]]; then
      log_error "missing assigned midground source: $source"
      exit 1
    fi
    treatment_value "$slot_treatment_key" brightness; slot_brightness="$_treatment_value_result"
    treatment_value "$slot_treatment_key" saturation; slot_saturation="$_treatment_value_result"
    first_nonempty "$slot_brightness" "$mid_scene_brightness" "$mid_brightness"; effective_mid_brightness="$_first_nonempty_result"
    first_nonempty "$slot_saturation" "$mid_scene_saturation" "$mid_saturation"; effective_mid_saturation="$_first_nonempty_result"
    scale_layout_size_value "$max_w"; scaled_max_w="$_scaled_value_result"
    scale_layout_size_value "$max_h"; scaled_max_h="$_scaled_value_result"
    scale_layout_pos_value "$x" x; scaled_x="$_scaled_value_result"
    scale_layout_pos_value "$y" y; scaled_y="$_scaled_value_result"
    panel="$tmp_dir/${name}-mid-${index}.png"
    make_panel "mid" "$source" "$scaled_max_w" "$scaled_max_h" "$rotate" "$panel" "$effective_mid_brightness" "$effective_mid_saturation" "$effective_shadow_style"
    safe_xy "$panel" "$scaled_x" "$scaled_y"; x="$_safe_x"; y="$_safe_y"

    if [[ "$effective_shadow_style" == "hard" ]]; then
      composite_args+=(
        "(" "$panel" -fill "#000000" -colorize 100 -channel A -evaluate multiply "0.46" +channel ")"
        -gravity northwest -geometry "+$((x + 6))+$((y + 6))" -composite
        "$panel" -gravity northwest -geometry "+${x}+${y}" -composite
      )
    else
      composite_args+=("$panel" -gravity northwest -geometry "+${x}+${y}" -composite)
    fi

    log_verbose "  $(style_muted "mid[$index]:") $(style_path "${mid_items[$index]}") $(style_muted "@") $(style_accent "${x},${y}") $(style_muted "${scaled_max_w}x${scaled_max_h}") $(style_muted "rot=")$(style_accent "${rotate}") $(style_muted "brightness=")$(style_accent "${effective_mid_brightness}") $(style_muted "saturation=")$(style_accent "${effective_mid_saturation}") $(style_muted "shadow=")$(style_accent "${effective_shadow_style}")"
    index=$((index + 1))
  done < <(slot_lines "$scene_idx" mid)

  index=0
  local effective_fg_brightness effective_fg_saturation
  while IFS='|' read -r max_w max_h rotate x y slot_treatment_key; do
    source="$(src "${hero_items[$index]}")"
    if [[ ! -f "$source" ]]; then
      log_error "missing assigned hero source: $source"
      exit 1
    fi
    treatment_value "$slot_treatment_key" brightness; slot_brightness="$_treatment_value_result"
    treatment_value "$slot_treatment_key" saturation; slot_saturation="$_treatment_value_result"
    first_nonempty "$slot_brightness" "$fg_scene_brightness" "$fg_brightness"; effective_fg_brightness="$_first_nonempty_result"
    first_nonempty "$slot_saturation" "$fg_scene_saturation" "$fg_saturation"; effective_fg_saturation="$_first_nonempty_result"
    scale_layout_size_value "$max_w"; scaled_max_w="$_scaled_value_result"
    scale_layout_size_value "$max_h"; scaled_max_h="$_scaled_value_result"
    scale_layout_pos_value "$x" x; scaled_x="$_scaled_value_result"
    scale_layout_pos_value "$y" y; scaled_y="$_scaled_value_result"
    panel="$tmp_dir/${name}-hero-${index}.png"
    make_panel "hero" "$source" "$scaled_max_w" "$scaled_max_h" "$rotate" "$panel" "$effective_fg_brightness" "$effective_fg_saturation" "$effective_shadow_style"
    safe_xy "$panel" "$scaled_x" "$scaled_y"; x="$_safe_x"; y="$_safe_y"

    if [[ "$effective_shadow_style" == "hard" ]]; then
      composite_args+=(
        "(" "$panel" -fill "#000000" -colorize 100 -channel A -evaluate multiply "0.62" +channel ")"
        -gravity northwest -geometry "+$((x + 6))+$((y + 6))" -composite
        "$panel" -gravity northwest -geometry "+${x}+${y}" -composite
      )
    else
      composite_args+=("$panel" -gravity northwest -geometry "+${x}+${y}" -composite)
    fi

    log_verbose "  $(style_muted "hero[$index]:") $(style_path "${hero_items[$index]}") $(style_muted "@") $(style_accent "${x},${y}") $(style_muted "${scaled_max_w}x${scaled_max_h}") $(style_muted "rot=")$(style_accent "${rotate}") $(style_muted "brightness=")$(style_accent "${effective_fg_brightness}") $(style_muted "saturation=")$(style_accent "${effective_fg_saturation}") $(style_muted "shadow=")$(style_accent "${effective_shadow_style}")"
    index=$((index + 1))
  done < <(slot_lines "$scene_idx" hero)

  index=0
  local encoded_text mode encoded_font fill stroke_color stroke_width point_size
  local kerning interline_spacing opacity gravity width height
  local decoded_text decoded_font text_panel scaled_point_size scaled_kerning
  local scaled_interline scaled_width scaled_height scaled_text_x scaled_text_y
  while IFS='|' read -r encoded_text mode encoded_font fill stroke_color stroke_width point_size \
    kerning interline_spacing opacity gravity x y width height rotate; do
    decoded_text="$(decode_base64 "$encoded_text")"
    decoded_font="$(decode_base64 "$encoded_font")"
    [[ -z "$point_size" ]] && point_size="120"
    [[ -z "$opacity" ]] && opacity="1"
    [[ -z "$gravity" ]] && gravity="northwest"
    [[ -z "$rotate" ]] && rotate="0"

    scale_layout_size_value "$point_size"; scaled_point_size="$_scaled_value_result"
    if (( scaled_point_size < 1 )); then
      scaled_point_size=1
    fi

    if [[ -n "$kerning" ]]; then
      scale_layout_size_value "$kerning"; scaled_kerning="$_scaled_value_result"
    else
      scaled_kerning=""
    fi

    if [[ -n "$interline_spacing" ]]; then
      scale_layout_size_value "${interline_spacing#-}"; scaled_interline="$_scaled_value_result"
      if [[ "$interline_spacing" == -* ]]; then
        scaled_interline="-$scaled_interline"
      fi
    else
      scaled_interline=""
    fi

    if [[ -n "$width" ]]; then
      scale_layout_size_value "$width"; scaled_width="$_scaled_value_result"
    else
      scaled_width=""
    fi

    if [[ -n "$height" ]]; then
      scale_layout_size_value "$height"; scaled_height="$_scaled_value_result"
    else
      scaled_height=""
    fi

    scale_layout_pos_value "$x" x; scaled_text_x="$_scaled_value_result"
    scale_layout_pos_value "$y" y; scaled_text_y="$_scaled_value_result"
    text_panel="$tmp_dir/${name}-text-${index}.png"
    make_text_panel "$decoded_text" "$mode" "$decoded_font" "$fill" "$stroke_color" "$stroke_width" \
      "$scaled_point_size" "$scaled_kerning" "$scaled_interline" "$opacity" "$gravity" "$scaled_width" \
      "$scaled_height" "$rotate" "$text_panel"
    format_geometry "$scaled_text_x" "$scaled_text_y"; geometry="$_geometry_result"
    composite_args+=("$text_panel" -gravity "$gravity" -geometry "$geometry" -composite)

    log_verbose "  $(style_muted "text[$index]:") mode=$(style_accent "${mode:-label}") point_size=$(style_accent "$scaled_point_size") gravity=$(style_accent "$gravity") geometry=$(style_accent "$geometry") font=$(style_accent "${decoded_font:-default}")"
    index=$((index + 1))
  done < <(slot_lines "$scene_idx" text)

  "${IM[@]}" "$canvas" "${composite_args[@]}" -quality "$render_quality" "$out_dir/${name}.jpg"
}

render_scene() {
  local scene_idx="$1"
  local name="${wallpaper_names[$scene_idx]}"
  local label="Rendering $(style_scene "$name") $(style_muted "($((scene_idx + 1))/${#wallpaper_names[@]})")"

  if spinner_enabled; then
    run_with_spinner "$label" render_scene_body "$scene_idx"
  else
    log_status "$label"
    render_scene_body "$scene_idx"
  fi

  log_status "$(style_success "Wrote") $(style_path "$out_dir/${name}.jpg")"
}

contact_sheet_columns() {
  local count="$1"
  if (( count <= 1 )); then
    printf '1\n'
  elif (( count <= 4 )); then
    printf '2\n'
  elif (( count <= 9 )); then
    printf '3\n'
  else
    printf '4\n'
  fi
}

# Assemble a thumbnail grid of all rendered scene outputs into a single JPG.
# Columns scale automatically: 1 scene → 1 col, ≤4 → 2, ≤9 → 3, else 4.
# Each thumbnail is padded/letterboxed to a uniform tile size with a frame border.
write_preview_contact_sheet() {
  local sheet="$out_dir/watchmen-preview-contact-sheet.jpg"
  local thumb_w=480
  local thumb_h=270
  local gap=20
  local tile_w=$((thumb_w + gap))
  local tile_h=$((thumb_h + gap))
  local columns rows idx row col input output blank
  local -a tile_paths=()
  local -a row_paths=()
  local -a row_inputs=()

  columns="$(contact_sheet_columns "${#wallpaper_names[@]}")"
  rows=$(( (${#wallpaper_names[@]} + columns - 1) / columns ))

  for ((idx=0; idx<${#wallpaper_names[@]}; idx++)); do
    input="$out_dir/${wallpaper_names[$idx]}.jpg"
    output="$tmp_dir/contact-tile-${idx}.jpg"
    "${IM[@]}" "$input" \
      -thumbnail "${thumb_w}x${thumb_h}" \
      -background "#101014" \
      -gravity center \
      -extent "${thumb_w}x${thumb_h}" \
      -bordercolor "$frame" \
      -border 4 \
      -background "#101014" \
      -gravity center \
      -extent "${tile_w}x${tile_h}" \
      "$output"
    tile_paths+=("$output")
  done

  blank="$tmp_dir/contact-blank.jpg"
  "${IM[@]}" -size "${tile_w}x${tile_h}" "xc:#101014" "$blank"

  for ((row=0; row<rows; row++)); do
    row_inputs=()
    for ((col=0; col<columns; col++)); do
      idx=$((row * columns + col))
      if (( idx < ${#tile_paths[@]} )); then
        row_inputs+=("${tile_paths[$idx]}")
      else
        row_inputs+=("$blank")
      fi
    done
    output="$tmp_dir/contact-row-${row}.jpg"
    "${IM[@]}" "${row_inputs[@]}" +append "$output"
    row_paths+=("$output")
  done

  "${IM[@]}" "${row_paths[@]}" -append "$sheet"
  log_status "$(style_success "Wrote") $(style_path "$sheet")"
}

apply_env_fallbacks
parse_args "$@"

load_scenes
apply_scene_file_overrides
apply_preview_modes
set_canvas_size_from_resolution "$output_resolution"
validate_settings

log_status "$(style_info "Starting wallpaper build")"
log_verbose "  $(style_muted "scenes:") $(style_path "$scenes_file")"
log_verbose "  $(style_muted "resolution:") $(style_accent "$output_resolution") $(style_muted "(${canvas_w}x${canvas_h})")"
log_verbose "  $(style_muted "source dir:") $(style_path "$src_dir")"
log_verbose "  $(style_muted "output:") $(style_path "$out_dir")"
log_verbose "  $(style_muted "bg mode/style:") $(style_accent "$bg_mode / $bg_style_override")"
log_verbose "  $(style_muted "bg treatment:") brightness=$(style_accent "$bg_brightness") saturation=$(style_accent "$bg_saturation")"
log_verbose "  $(style_muted "bg image defaults:") blur=$(style_accent "$bg_image_blur") brightness=$(style_accent "$bg_image_brightness") saturation=$(style_accent "$bg_image_saturation") vignette=$(style_accent "$bg_image_vignette") wash_blend=$(style_accent "$bg_image_wash_blend") wash_opacity=$(style_accent "$bg_image_wash_opacity")"
log_verbose "  $(style_muted "mid treatment:") brightness=$(style_accent "$mid_brightness") saturation=$(style_accent "$mid_saturation")"
log_verbose "  $(style_muted "fg treatment:") brightness=$(style_accent "$fg_brightness") saturation=$(style_accent "$fg_saturation")"
log_verbose "  $(style_muted "shadow style:") $(style_accent "$shadow_style")"
if (( validate_only )); then
  log_verbose "  $(style_muted "mode:") $(style_accent "validate-only")"
fi
if (( probe_render )); then
  log_verbose "  $(style_muted "probe render:") $(style_accent "enabled") $(style_muted "quality=")$(style_accent "$render_quality")"
fi
if (( preview_contact_sheet )); then
  log_verbose "  $(style_muted "preview sheet:") $(style_accent "enabled")"
fi

init_scene_refs
load_slot_data
validate_scene_definitions
load_declared_images
load_sources
validate_declared_images
init_source_usage
assign_sources_by_scene
validate_assignments
prepare_backgrounds

if (( validate_only )); then
  validate_scene_geometries
  log_status "$(style_success "Validation passed") $(style_muted "for") $(style_accent "${#wallpaper_names[@]}") $(style_muted "scene(s); assigned") $(style_accent "${#all_sources[@]}") $(style_muted "available source(s)")"
  if (( validation_warning_count > 0 )); then
    log_status "$(style_warn "Geometry warnings:") $(style_accent "$validation_warning_count")"
  fi
  exit 0
fi

mkdir -p "$out_dir"
build_report="$out_dir/watchmen-build-report.txt"
write_build_report

for i in "${!wallpaper_names[@]}"; do
  render_scene "$i"
done

if (( preview_contact_sheet )); then
  write_preview_contact_sheet
fi

log_status "$(style_success "Wrote") $(style_path "$build_report")"
log_status "$(style_success "Build complete")"
