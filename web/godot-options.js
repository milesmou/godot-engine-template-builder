// Source: SConstruct and modules/ in Godot's 4.5–4.8 stable tags.
// The published patch releases in each series share this set of displayed switches.
const shared = [
  "disable_3d", "gridmap", "disable_advanced_gui", "deprecated",
  "disable_physics_2d", "godot_physics_2d", "disable_physics_3d", "godot_physics_3d",
  "jolt_physics", "disable_navigation_2d", "disable_navigation_3d", "disable_xr", "webxr", "mobile_vr",
  "csg", "fbx", "gltf", "meshoptimizer", "vhacd", "noise",
  "bmp", "jpg", "svg", "tga", "webp", "hdr", "tinyexr",
  "astcenc", "basis_universal", "bcdec", "dds", "etcpak", "ktx",
  "interactive_music", "mp3", "ogg", "vorbis", "theora",
  "mbedtls", "websocket", "webrtc", "enet", "multiplayer", "upnp", "jsonrpc",
  "gdscript", "text_server_adv", "msdfgen", "brotli", "zip", "minizip",
];

const series45 = new Set([...shared, "regex"]);
const series46 = new Set([...shared, "regex", "disable_overrides"]);
const series47 = new Set([...series46, "visual_shader"]);
const series48 = new Set([...shared, "disable_overrides", "visual_shader", "disable_2d", "tilemap"]);

// These features are built in on the releases without a corresponding switch.
export const builtInWithoutSwitch = new Set(["disable_2d", "tilemap", "visual_shader", "disable_overrides", "regex"]);

export const releases = {
  "4.8.stable": series48,
  "4.7.2.stable": series47,
  "4.7.1.stable": series47,
  "4.7.stable": series47,
  "4.6.3.stable": series46,
  "4.6.2.stable": series46,
  "4.6.1.stable": series46,
  "4.6.stable": series46,
  "4.5.2.stable": series45,
  "4.5.1.stable": series45,
  "4.5.stable": series45,
};
