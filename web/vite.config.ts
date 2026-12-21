import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// 개발 중에는 /api를 이 Mac의 Hatch 서버로 넘긴다(같은 주소라 CORS가 필요 없다).
export default defineConfig({
  plugins: [react()],
  // 별도 배포 폴더에서 의존성 링크가 원본을 가리켜도 앱과 렌더러는 같은 React를 쓴다.
  resolve: { dedupe: ['react', 'react-dom', 'scheduler'] },
  // 업데이트 노트(1.1.4, src/notes.ts): 지금 판. release-mac.sh가 RAILPUNCH_VERSION을 넘긴다(없으면 묶인 노트 중 가장 높은 판)
  define: { __RP_VERSION__: JSON.stringify(process.env.RAILPUNCH_VERSION ?? '') },
  // rtc.html: 판매용 연결 시제품(휴대폰과 Mac을 WebRTC로 직접 잇기). server/rtc.go와 짝.
  build: { rollupOptions: { input: { main: 'index.html', rtc: 'rtc.html' } } },
  server: {
    port: 5179,
    strictPort: true,
    // 개발 서버가 내주는 파일: web과, 업데이트 노트 원본(notes/)·형식(edge/src/notesFormat.ts)만. 저장소 전체를 열지 않는다
    // (allow를 쓰면 기본값이 덮여 '.'을 꼭 넣는다. 빌드는 이 설정과 상관없이 읽힌다)
    fs: { allow: ['.', '../notes'] },
    proxy: {
      '/api': { target: 'http://127.0.0.1:4317', ws: true },
    },
  },
})
