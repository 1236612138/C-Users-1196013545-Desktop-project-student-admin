import http from 'k6/http';
import { check, sleep } from 'k6';
import { Trend, Counter, Rate } from 'k6/metrics';

// ------ 自定义指标 ------
export let latency = new Trend('enroll_latency', true); // 延迟趋势
export let success = new Rate('enroll_success');        // 成功率
export let lock_conflict = new Counter('enroll_lock_conflict'); // Redis 锁冲突次数
export let errors = new Counter('enroll_errors');       // 错误次数

// ------ 压测参数（阶梯式上升至1000并发） ------
export let options = {
  stages: [
    { duration: '10s', target: 2000 },   // 热身
    { duration: '10s', target: 4000 },
    { duration: '10s', target: 6000 },
    { duration: '10s', target: 8000 },
    { duration: '30s', target: 10000 },  // 维持1000并发
    { duration: '20s', target: 0 },     // 平滑降载
  ],
  thresholds: {
    'http_req_failed': ['rate<0.01'],           // 错误率 < 1%
    'http_req_duration': ['p(95)<500'],         // 95% 请求 < 500ms
    'enroll_latency': ['p(95)<300'],            // 自定义指标：95%延迟 < 300ms
    'enroll_success': ['rate>0.80'],            // 成功率 > 80%
  },
};

// ------ 环境变量 ------
const BASE = __ENV.BASE || 'http://localhost:8080';
const STUDENT_ID = __ENV.STUDENT_ID || '20001';
const PASS = __ENV.PASS || '123456';
const SECTION = Number(__ENV.SECTION || '101');

// ------ 登录阶段 ------
export function setup() {
  console.log(`🔐 正在登录 ${BASE}/api/login ...`);
  const res = http.post(
    `${BASE}/api/login`,
    JSON.stringify({ user_id: Number(STUDENT_ID), password: PASS }),
    { headers: { 'Content-Type': 'application/json' } }
  );

  if (res.status !== 200) {
    console.error(`❌ 登录失败：HTTP ${res.status}`);
    throw new Error('login failed');
  }

  let token;
  try {
    const body = res.json();
    token = body.token;
  } catch (e) {
    console.error(`❌ 登录返回非JSON: ${res.body}`);
    throw new Error('invalid login response');
  }

  if (!token) throw new Error('no token received');
  console.log(`✅ 登录成功，Token = ${token}`);
  return { token };
}

// ------ 主循环（选课请求） ------
export default function (data) {
  const t0 = Date.now();

  const res = http.post(
    `${BASE}/api/enroll`,
    JSON.stringify({ section_id: SECTION }),
    {
      headers: {
        'Content-Type': 'application/json',
        'X-Token': data.token,
      },
      timeout: '10s',
    }
  );

  const dt = Date.now() - t0;
  latency.add(dt);

  const ok = check(res, { 'status 200': (r) => r.status === 200 });
  if (!ok) {
    errors.add(1);
    return;
  }

  const txt = res.body ? String(res.body).toUpperCase() : '';
  if (txt.includes('BUSY_RETRY_LATER')) {
    lock_conflict.add(1);
  }

  if (
    txt.includes('ENROLL') ||
    txt.includes('WAIT') ||
    txt.includes('ALREADY_ENROLLED')
  ) {
    success.add(1);
  } else {
    errors.add(1);
  }

  sleep(0.2); // 每个虚拟用户请求间隔 0.2 秒
}
