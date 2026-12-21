// 1.3.0 짝 기기 줄(DESIGN 「짝 기기 줄」): Mac 화면 「짝 맺은 휴대폰」 목록과 설정 「기기」 탭 「본인 확인」 칸(ui22)이 같은 꼴로 쓴다.
// 아이콘(휴대폰·태블릿·컴퓨터) + 이름 14px 600(+ 시험 주소 칩) / [시험 주소 한 줄, 말줄임] / 둘째 줄 12.5px ink-2 「[자동 설명] · 날짜 짝 맺음 · 마지막 연결 · 지문 …EF01」
import type { ReactNode } from 'react'
import { Monitor, Smartphone, Tablet } from 'lucide-react'
import type { RtcDevice } from './live'
import { t } from './i18n/core'
import { devIcon, devName, devParts, fpTail, testHost } from './devInfo'
import { staleDevice } from './pairRules.ts'

const ICON = { phone: Smartphone, tablet: Tablet, desktop: Monitor }

/** name: 이름 자리를 바꿔 끼울 때(이름 바꾸기 입력칸). after: 이름 뒤(연필 단추). children: 셋째 줄(「패스키 · PIN」 등). online: 지금 연결됨(목록 응답 online).
    now: 오래 안 씀을 잴 시각(부르는 쪽이 갱신해 넘긴다, 날이 바뀌면 다시 잼). 없으면 칩을 두지 않는다 */
export function PairDevice({ d, name, after, children, online = false, now }: { d: RtcDevice; name?: ReactNode; after?: ReactNode; children?: ReactNode; online?: boolean; now?: number }) {
  const Icon = ICON[devIcon(d)]
  const host = testHost(d)
  const fp = fpTail(d.fp)
  const stale = now !== undefined && staleDevice(d, now, online)
  const segs: ReactNode[] = [...devParts(d, online), ...(fp ? [<>{t('pairRow.fp')} <span className="mono" title={d.fp}>…{fp}</span></>] : [])]
  return (
    <div className="pdev">
      <Icon size={18} className="pdev__ic" aria-hidden />
      <div className="pdev__main">
        <div className="pdev__name">
          {name ?? <strong>{devName(d)}</strong>}
          {/* 오래 안 씀 칩(DESIGN): 시험 주소 칩과 같은 꼴, 둘 다면 앞. 권유는 칩만 한다(단추 모양은 그대로) */}
          {/* 칩과 연필은 한 묶음(nowrap): 이름이 길어 꺾여도 연필이 홀로 다음 줄로 가지 않는다(12/11 실기 R-43, 400px 「휴대폰 연결」) */}
          {(stale || host || after) && (
            <span className="pdev__tail">
              {stale && <span className="tk__tag pdev__chip" title={t('pairRow.staleTip')}>{t('pairRow.staleChip')}</span>}
              {host && <span className="tk__tag pdev__chip" title={host}>{t('pairRow.testChip')}</span>}
              {after}
            </span>
          )}
        </div>
        {host && <span className="pdev__sub pdev__host" title={host}>{host}</span>}
        {/* 「 · 」로 나눈 마디마다 nowrap: 마디 사이(빈칸)에서만 꺾인다. 「 ·」는 앞 마디 끝에 붙여 줄이 「·」로 시작하지 않게(R-58) */}
        <span className="pdev__sub">
          {segs.map((x, i) => <span key={i}>{i > 0 && ' '}<span className="pdev__part">{x}{i < segs.length - 1 && ' ·'}</span></span>)}
        </span>
        {children}
      </div>
    </div>
  )
}
