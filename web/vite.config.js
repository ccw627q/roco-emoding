import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// 构建产物直接输出到 Go embed 目录，dev 时把 /api 与 /api/stream 代理到后端。
const backend = 'http://localhost:4939'
const proxy = {
  '/api': { target: backend, changeOrigin: true },
  '/img': { target: backend, changeOrigin: true },
}

export default defineConfig({
  plugins: [react()],
  // 每次构建注入唯一版本串给 /img/?v=，防止升级发版后浏览器沿用旧图强缓存（尤其大地图底图）。
  define: {
    __IMG_VER__: JSON.stringify(Date.now().toString(36)),
  },
  build: {
    outDir: '../internal/server/web',
    emptyOutDir: true,
  },
  server: { proxy },
  // `vite preview` 也代理到后端,便于用生产构建验证拆包/首屏,而不覆盖 embed 产物。
  preview: { port: 4173, proxy },
})
