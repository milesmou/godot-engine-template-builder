import { builtInWithoutSwitch, releases } from "./godot-options.js";

export const versions = Object.keys(releases);

const groups = [
  ["场景与界面", [
    ["disable_2d", "2D 场景", "Sprite2D、Camera2D 等二维节点"],
    ["disable_3d", "3D 场景", "三维节点、模型、灯光和相机"],
    ["tilemap", "瓦片地图", "TileMapLayer 和 TileSet"],
    ["gridmap", "三维网格地图", "GridMap 和 MeshLibrary"],
    ["disable_advanced_gui", "高级界面控件", "Tree、TextEdit 等高级控件"],
    ["deprecated", "旧 API 兼容层", "保留已弃用的类、方法和属性"],
  ]],
  ["物理、导航与 XR", [
    ["disable_physics_2d", "2D 物理系统", "二维刚体、碰撞和区域"],
    ["godot_physics_2d", "Godot 2D 物理后端", "Godot 内置二维物理引擎"],
    ["disable_physics_3d", "3D 物理系统", "三维刚体、碰撞和区域"],
    ["godot_physics_3d", "Godot 3D 物理后端", "Godot 内置三维物理引擎"],
    ["jolt_physics", "Jolt 3D 物理后端", "使用 Jolt 作为三维物理引擎"],
    ["disable_navigation_2d", "2D 导航系统", "二维寻路节点和服务器"],
    ["disable_navigation_3d", "3D 导航系统", "三维导航网格和寻路"],
    ["disable_xr", "XR 节点与服务", "XRServer、控制器和空间追踪节点"],
    ["webxr", "WebXR", "通过浏览器 WebXR API 访问 XR 设备"],
    ["mobile_vr", "移动 VR", "基于设备传感器的基础头部追踪"],
  ]],
  ["3D 资源与着色器", [
    ["csg", "CSG 布尔几何", "CSGBox3D、CSGCombiner3D 等节点"],
    ["fbx", "FBX", "通过 FBXDocument 加载模型和动画"],
    ["gltf", "glTF / GLB", "通过 GLTFDocument 读写模型和场景"],
    ["meshoptimizer", "网格简化与 LOD", "网格压缩、简化和细节层级"],
    ["vhacd", "凸包分解", "将三维网格拆成凸碰撞体"],
    ["visual_shader", "视觉着色器", "加载和使用 VisualShader 资源"],
    ["noise", "FastNoiseLite", "生成噪声纹理和程序化数据"],
  ]],
  ["图片格式", [
    ["bmp", "BMP", "加载 BMP 位图"],
    ["jpg", "JPEG", "读取和写入 JPEG"],
    ["svg", "SVG", "将 SVG 矢量图栅格化"],
    ["tga", "TGA", "加载 Targa 图片"],
    ["webp", "WebP", "读取和写入 WebP 纹理"],
    ["hdr", "Radiance HDR", "加载高动态范围图像"],
    ["tinyexr", "OpenEXR", "加载 EXR 图像"],
  ]],
  ["压缩纹理", [
    ["astcenc", "ASTC", "ASTC 纹理的编码和解码"],
    ["basis_universal", "Basis Universal", "通用压缩纹理转码"],
    ["bcdec", "BC 纹理解码", "读取和转换 BC 压缩纹理"],
    ["dds", "DDS 容器", "加载 DDS 纹理和立方体贴图"],
    ["etcpak", "ETC 纹理压缩", "ETC 系列纹理压缩"],
    ["ktx", "KTX 容器", "读取 KTX 压缩纹理"],
  ]],
  ["音频与视频", [
    ["interactive_music", "互动音乐", "分层播放、同步和片段切换"],
    ["mp3", "MP3", "解码和播放 MP3 音频"],
    ["ogg", "Ogg 容器", "读取 Ogg 容器数据包"],
    ["vorbis", "Ogg Vorbis", "解码和播放 Vorbis 音频"],
    ["theora", "Theora 视频", "播放 Ogg Theora 视频"],
  ]],
  ["网络与联机", [
    ["mbedtls", "TLS", "TLS 加密传输和证书校验"],
    ["websocket", "WebSocket", "WebSocketPeer 等长连接接口"],
    ["webrtc", "WebRTC", "浏览器实时通信和数据通道"],
    ["enet", "ENet", "ENetMultiplayerPeer 和底层可靠传输"],
    ["multiplayer", "高层多人联机", "RPC、节点生成和属性同步"],
    ["upnp", "UPnP", "路由器发现与端口映射"],
    ["jsonrpc", "JSON-RPC", "JSONRPC 消息处理接口"],
  ]],
  ["脚本、文字与归档", [
    ["gdscript", "GDScript", "执行游戏中的 GDScript 脚本"],
    ["regex", "正则表达式", "RegEx 和 RegExMatch"],
    ["text_server_adv", "高级文本排版", "复杂文字塑形、双向排版和字体支持"],
    ["msdfgen", "MSDF 字体", "生成适合缩放的 MSDF 字体图集"],
    ["brotli", "Brotli / WOFF2", "Brotli 解压与 WOFF2 字体支持"],
    ["zip", "ZIP 读写", "ZIPReader 和 ZIPPacker"],
    ["minizip", "Minizip 归档支持", "用于 ZIP 模块和引擎中的 ZIP 归档"],
    ["disable_overrides", "项目设置覆盖", "读取 override.cfg 覆盖项目设置"],
  ]],
];

export const knownOptions = new Set(groups.flatMap(([, items]) => items.map(([key]) => key)));

export function disableArgument(key, version) {
  if (key.startsWith("disable_")) return `${key}=yes`;
  if (["deprecated", "brotli", "minizip"].includes(key)) return `${key}=no`;
  const module = key === "mp3" && version.startsWith("4.5.") ? "minimp3" : key;
  return `module_${module}_enabled=no`;
}

export function moduleGroups(version) {
  const switches = releases[version];
  return groups.map(([title, items]) => [title, items.map(([key, name, description]) => {
    const trimmable = switches.has(key);
    return { key, name, description, trimmable, builtIn: !trimmable && builtInWithoutSwitch.has(key) };
  })]);
}

export function buildArguments(version, target, disabled) {
  const options = disabled.filter((key) => releases[version].has(key)).map((key) => disableArgument(key, version));
  if (options.includes("module_text_server_adv_enabled=no")) options.push("module_text_server_fb_enabled=yes");
  return ["platform=web", `target=${target}`, ...options];
}

export function unavailableOptions(version, disabled) {
  const available = releases[version];
  return groups.flatMap(([, items]) =>
    items.filter(([key]) => disabled.includes(key) && !available.has(key)).map(([, label]) => label));
}
