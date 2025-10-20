// ======= main.js：登录/角色控制 + 面板（含支付/改密/管理员删除学生） =======

console.log("[ui] main.js loaded");

// ---------- 小工具 ----------
const $ = (s) => document.querySelector(s);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const numOrZero = (v) => { const n = parseInt(v, 10); return Number.isFinite(n) ? n : 0; };
const fmtTime = (t) => (t ? String(t).replace("T", " ").replace("Z", "") : "");
function showErr(e) {
  const msg = e?.message || String(e);
  console.error(e);
  if (msg.includes("会话") || msg.includes("未登录")) {
    alert("会话未建立或已失效，请先退出并重新登录。");
  } else {
    alert(msg);
  }
}

// ---------- 等 Wails 绑定 ----------
let svcReady = null;
function waitService(timeoutMs = 15000) {
  if (svcReady) return svcReady;
  svcReady = new Promise(async (resolve, reject) => {
    const t0 = Date.now();
    while (true) {
      if (window.go?.backend?.Service) return resolve(window.go.backend.Service);
      if (Date.now() - t0 > timeoutMs) return reject(new Error("Wails 绑定未就绪：window.go.backend.Service 不存在"));
      await sleep(50);
    }
  });
  return svcReady;
}
function ensureSvcOrToast() {
  if (!window.go?.backend?.Service) { alert("⚠️ 后端还没就绪，请稍等再试。"); return null; }
  return window.go.backend.Service;
}

// ---------- 登录 & 角色 ----------
let currentUser = null;   // { id, role, name? }
let sessionToken = null;  // 后端返回的 token

function getRoleFromId(id) {
  const n = parseInt(id, 10);
  if (!Number.isFinite(n)) return null;
  if (n >= 90000) return "admin";
  if (n >= 30000 && n < 40000) return "teacher";
  if (n >= 20000 && n < 30000) return "student";
  return null;
}

function applyRoleTabs(role) {
  document.querySelectorAll("#tabs .tab").forEach(btn => {
    const canSee =
      btn.classList.contains(role) ||
      (btn.classList.contains("admin") && role==="admin") ||
      (btn.classList.contains("teacher") && role==="teacher") ||
      (btn.classList.contains("student") && role==="student");
    btn.classList.toggle("hidden", !canSee);
  });
  const first = Array.from(document.querySelectorAll("#tabs .tab")).find(b => !b.classList.contains("hidden"));
  document.querySelectorAll(".tab").forEach(b => b.classList.remove("active"));
  document.querySelectorAll(".panel").forEach(p => p.classList.remove("active"));
  if (first) {
    first.classList.add("active");
    const target = first.getAttribute("data-target");
    document.getElementById(target)?.classList.add("active");
  }
}

function autofillIdsByRole() {
  if (!currentUser) return;
  const id = String(currentUser.id);
  if (currentUser.role === "student") {
    ["t_student","g_student","s_student","b_student","e_student"].forEach(k => {
      const el = document.getElementById(k);
      if (el && !el.value) el.value = id;
    });
  }
}

async function doLogin() {
  const id = $("#login-id")?.value.trim();
  const pass = $("#login-pass")?.value ?? "";
  if (!id) return alert("请输入学号/工号");
  if (!pass) return alert("请输入密码（初始为 123456）");

  const roleGuess = getRoleFromId(id);
  if (!roleGuess) return alert("账号不在示例范围：学生20001/老师30001/管理员90001");

  const svc = ensureSvcOrToast(); if (!svc) return;

  try {
    const r = await svc.Login(parseInt(id, 10), pass);
    if (!r || typeof r !== "object" || !r.token) {
      alert("登录成功但未返回 token（请检查 Wails 绑定是否已重新生成）");
      console.warn("Login 返回：", r);
      return;
    }
    sessionToken = r.token;
    const name = r.sess?.name || "";
    const role = r.sess?.role || roleGuess;
    currentUser  = { id, role, name };
    console.log("[login] token=", sessionToken, " sess=", r.sess);
  } catch (e) {
    showErr(e);
    return;
  }

  $("#panel-login").classList.remove("active");
  const namePart = currentUser.name ? ` ${currentUser.name} ` : " ";
  $("#whoami").textContent = `当前身份：${currentUser.role}${namePart}（${id}）`;
  $("#whoami").classList.remove("hidden");
  $("#btn-logout").classList.remove("hidden");
  $("#tabs").classList.remove("hidden");

  applyRoleTabs(currentUser.role);
  autofillIdsByRole();
}

async function doLogout() {
  try {
    const svc = ensureSvcOrToast(); if (svc && sessionToken) {
      await svc.Logout(sessionToken);
    }
  } catch (_) {}
  currentUser = null;
  sessionToken = null;
  $("#whoami").classList.add("hidden");
  $("#btn-logout").classList.add("hidden");
  $("#tabs").classList.add("hidden");
  document.querySelectorAll(".panel").forEach(p => p.classList.remove("active"));
  $("#panel-login").classList.add("active");
}

// ---------- Tab ----------
function initTabs() {
  document.querySelectorAll(".tab").forEach((btn) => {
    btn.addEventListener("click", () => {
      if (btn.classList.contains("hidden")) return;
      document.querySelectorAll(".tab").forEach((b) => b.classList.remove("active"));
      document.querySelectorAll(".panel").forEach((p) => p.classList.remove("active"));
      btn.classList.add("active");
      const target = btn.getAttribute("data-target");
      document.getElementById(target)?.classList.add("active");
    });
  });
}

// ---------- Demo 学生表 ----------
async function refreshDemo() {
  const svc = ensureSvcOrToast(); if (!svc) return;
  try {
    const data = await svc.List();
    const tbody = $("#students tbody"); if (!tbody) return;
    tbody.innerHTML = "";
    (data || []).forEach((stu) => {
      const tr = document.createElement("tr");
      tr.innerHTML = `
        <td>${stu.id}</td>
        <td>${stu.name}</td>
        <td>${stu.dept}</td>
        <td>${stu.score}</td>
        <td>${currentUser?.role==="admin" ? `<button data-del="${stu.id}">删除</button>` : ""}</td>
      `;
      tbody.appendChild(tr);
    });
  } catch (e) { showErr(e); }
}
async function addDemo() {
  if (currentUser?.role !== "admin") return alert("仅管理员可操作");
  const svc = ensureSvcOrToast(); if (!svc) return;
  const name = $("#name")?.value.trim();
  const dept = $("#dept")?.value.trim();
  const score = numOrZero($("#score")?.value);
  if (!name || !dept) return alert("请填写完整信息");
  try {
    await svc.Create(name, dept, score);
    $("#name").value = ""; $("#dept").value = ""; $("#score").value = "";
    await refreshDemo();
  } catch (e) { showErr(e); }
}
async function delDemo(id) {
  if (currentUser?.role !== "admin") return alert("仅管理员可操作");
  const svc = ensureSvcOrToast(); if (!svc) return;
  if (!confirm("确定删除？")) return;
  try { await svc.Delete(id); await refreshDemo(); }
  catch (e) { showErr(e); }
}
function initDemoPanel() {
  $("#add")?.addEventListener("click", addDemo);
  $("#refresh-demo")?.addEventListener("click", refreshDemo);
  $("#students")?.addEventListener("click", (ev) => {
    const id = ev.target?.getAttribute?.("data-del");
    if (id) delDemo(parseInt(id, 10));
  });
}

// ---------- 成绩单（改：用鉴权接口） ----------
function initTranscript() {
  $("#btn-transcript")?.addEventListener("click", async () => {
    const svc = ensureSvcOrToast(); if (!svc) return;
    let sidRaw = $("#t_student")?.value.trim();
    // 学生登录可空；后台会强制学生仅能查自己
    const limit = numOrZero($("#t_limit")?.value) || 50;
    const offset = numOrZero($("#t_offset")?.value) || 0;
    const sid = sidRaw ? parseInt(sidRaw, 10) : 0;

    try {
      if (!sessionToken) return alert("请先登录");
      const rows = await svc.TranscriptAuth(sessionToken, sid, limit, offset);
      const tbody = $("#table-transcript tbody"); if (!tbody) return;
      tbody.innerHTML = "";
      (rows || []).forEach((r) => {
        const tr = document.createElement("tr");
        tr.innerHTML = `
          <td>${r.student_id}</td>
          <td>${r.student_name}</td>
          <td>${r.dept_code}</td>
          <td>${r.course_id}</td>
          <td>${r.course_name}</td>
          <td>${r.credit?.toFixed?.(1) ?? r.credit}</td>
          <td>${r.score?.toFixed?.(1) ?? r.score}</td>
          <td>${r.grade_point ?? ""}</td>
          <td>${r.quality_points ?? ""}</td>
          <td>${fmtTime(r.graded_at)}</td>
        `;
        tbody.appendChild(tr);
      });
    } catch (e) { showErr(e); }
  });
}

// ---------- GPA（改：用鉴权接口） ----------
function initGPA() {
  $("#btn-gpa")?.addEventListener("click", async () => {
    const svc = ensureSvcOrToast(); if (!svc) return;
    let sidRaw = $("#g_student")?.value.trim();
    const limit = numOrZero($("#g_limit")?.value) || 50;
    const offset = numOrZero($("#g_offset")?.value) || 0;
    const sid = sidRaw ? parseInt(sidRaw, 10) : 0;

    try {
      if (!sessionToken) return alert("请先登录");
      const rows = await svc.GPAAuth(sessionToken, sid, limit, offset);
      const tbody = $("#table-gpa tbody"); if (!tbody) return;
      tbody.innerHTML = "";
      (rows || []).forEach((r) => {
        const tr = document.createElement("tr");
        tr.innerHTML = `
          <td>${r.student_id}</td>
          <td>${r.student_name}</td>
          <td>${r.gpa != null ? Number(r.gpa).toFixed(2) : ""}</td>
          <td>${r.total_credits != null ? Number(r.total_credits).toFixed(1) : ""}</td>
        `;
        tbody.appendChild(tr);
      });
    } catch (e) { showErr(e); }
  });
}

// ---------- 课表（改：用鉴权接口） ----------
async function refreshSchedule(sid, term) {
  const svc = ensureSvcOrToast(); if (!svc) return;
  if (!sessionToken) { alert("请先登录"); return; }
  const rows = await svc.ScheduleAuth(sessionToken, sid, term || "", 50, 0);
  const tbody = $("#table-schedule tbody"); if (!tbody) return;
  tbody.innerHTML = "";
  (rows || []).forEach((r) => {
    const tr = document.createElement("tr");
    tr.innerHTML = `
      <td>${r.student_id}</td>
      <td>${r.student_name}</td>
      <td>${r.section_id}</td>
      <td>${r.course_id}</td>
      <td>${r.course_name}</td>
      <td>${r.term_code}</td>
      <td>${r.weekday}</td>
      <td>${r.start_time}</td>
      <td>${r.end_time}</td>
      <td>${r.room}</td>
      <td>${r.teacher}</td>
      <td>${r.status}</td>
    `;
    tbody.appendChild(tr);
  });
}
function initSchedule() {
  $("#btn-schedule")?.addEventListener("click", async () => {
    let sidRaw = $("#s_student")?.value.trim();
    const term = $("#s_term")?.value.trim();
    const sid = sidRaw ? parseInt(sidRaw, 10) : 0;
    try { await refreshSchedule(sid, term); }
    catch (e) { showErr(e); }
  });
}

// ---------- 学费（改：用鉴权接口） ----------
function initTuition() {
  // 查询账单
  $("#btn-bills")?.addEventListener("click", async () => {
    const svc = ensureSvcOrToast(); if (!svc) return;
    const sidRaw = $("#b_student")?.value.trim();
    const sid = sidRaw ? parseInt(sidRaw, 10) : 0;

    try {
      if (!sessionToken) return alert("请先登录");
      const rows = await svc.TuitionAuth(sessionToken, sid);
      const tbody = $("#table-bills tbody"); if (!tbody) return;
      tbody.innerHTML = "";

      (rows || []).forEach((r) => {
        const remain = Number(r.balance || 0);
        const tr = document.createElement("tr");
        tr.innerHTML = `
          <td>${r.bill_id}</td>
          <td>${r.student_id}</td>
          <td>${r.term_code}</td>
          <td>${Number(r.amount_due).toFixed(2)}</td>
          <td>${Number(r.paid).toFixed(2)}</td>
          <td>${Number(r.scholarship).toFixed(2)}</td>
          <td>${Number(r.balance).toFixed(2)}</td>
          <td>${fmtTime(r.generated_at)}</td>
          <td>
            <input type="number" min="0" step="0.01" class="pay-amt" style="width:90px"
                   value="${remain > 0 ? remain.toFixed(2) : '0.00'}" />
            <button class="pay-btn" data-bill="${r.bill_id}">支付</button>
          </td>
        `;
        tbody.appendChild(tr);
      });
    } catch (e) { showErr(e); }
  });

  // 支付（已用鉴权接口）
  $("#table-bills")?.addEventListener("click", async (ev) => {
    const btn = ev.target.closest(".pay-btn");
    if (!btn) return;
    const billID = parseInt(btn.getAttribute("data-bill"), 10);
    const tr = btn.closest("tr");
    const amtInput = tr?.querySelector(".pay-amt");
    const amount = Number(amtInput?.value || "0");
    if (!billID || amount <= 0) return alert("请输入正确的支付金额");

    const svc = ensureSvcOrToast(); if (!svc) return;
    try {
      if (!sessionToken) {
        alert("会话未建立或已失效，请先退出并重新登录。");
        return;
      }
      const res = await svc.PayAuth(sessionToken, billID, amount);
      alert("✅ 支付结果：" + (res?.status || res || "success"));
      $("#btn-bills").click();
    } catch (e) { showErr(e); }
  });
}

// ---------- 选课/退课 + 压测 ----------
// 说明：Enroll/Drop 仍保留无鉴权版本（可指定任意学生ID），
// 因为目前后端 EnrollAuth/DropAuth 会强制使用当前用户ID，
// 管理员想替别人操作会受限。等你需要时我们再一起扩展后端接口。
function initEnroll() {
  const logEl = $("#enroll-result");
  const log = (m) => { if (logEl) { logEl.textContent += m + "\n"; logEl.scrollTop = logEl.scrollHeight; } };
  const clearLog = () => { if (logEl) logEl.textContent = ""; };

  $("#btn-enroll")?.addEventListener("click", async () => {
    const svc = ensureSvcOrToast(); if (!svc) return;
    let sid = numOrZero($("#e_student")?.value);
    if (!sid && currentUser?.role === "student") sid = parseInt(currentUser.id, 10);
    const sec = numOrZero($("#e_section")?.value);
    if (!sid || !sec) return alert("请输入学生ID和分班ID（学生可只填分班ID）");

    try {
      const result = await svc.Enroll(sid, sec);
      alert("✅ 选课结果：" + result);
    } catch (e) { showErr(e); }
  });

  $("#btn-drop")?.addEventListener("click", async () => {
    const svc = ensureSvcOrToast(); if (!svc) return;
    let sid = numOrZero($("#e_student")?.value);
    if (!sid && currentUser?.role === "student") sid = parseInt(currentUser.id, 10);
    const sec = numOrZero($("#e_section")?.value);
    if (!sid || !sec) return alert("请输入学生ID和分班ID（学生可只填分班ID）");

    try {
      const result = await svc.Drop(sid, sec);
      alert("🗑️ 退课结果：" + result);
    } catch (e) { showErr(e); }
  });

  async function bench(fn, label) {
    clearLog();
    let sid = numOrZero($("#e_student")?.value);
    if (!sid && currentUser?.role === "student") sid = parseInt(currentUser.id, 10);
    const sec = numOrZero($("#e_section")?.value);
    if (!sid || !sec) return alert("请输入学生ID和分班ID（学生可只填分班ID）");
    let conc = numOrZero($("#e_conc")?.value) || 50;
    log(`开始压测：${label} | 学生=${sid} 分班=${sec} | 并发=${conc}`);
    const t0 = performance.now();

    const tasks = [];
    for (let i = 0; i < conc; i++) {
      tasks.push(fn(sid, sec).then(
        (r) => ({ ok: true, msg: r }),
        (e) => ({ ok: false, msg: e?.message || String(e) })
      ));
      if (i % 5 === 0) await sleep(20);
    }
    const res = await Promise.all(tasks);
    const dt = (performance.now() - t0).toFixed(0);
    let ok = 0, wait = 0, full = 0, dup = 0, err = 0;
    res.forEach((r) => {
      if (!r.ok) { err++; return; }
      const m = (r.msg || "").toUpperCase();
      if (m.includes("CONFIRM")) ok++;
      else if (m.includes("WAIT")) wait++;
      else if (m.includes("FULL")) full++;
      else if (m.includes("DUP")) dup++;
      else ok++;
    });
    log(`完成：${label} 并发=${conc} 用时=${dt}ms`);
    log(`统计：确认=${ok} 候补=${wait} 满额=${full} 重复=${dup} 错误=${err}`);
    res.slice(0, 10).forEach((r, i) => log(`#${i + 1} ${r.ok ? "OK" : "ERR"} ${r.msg}`));
  }

  const svcCall = () => ensureSvcOrToast();
  const enrollOnce = async (sid, sec) => (await svcCall()).Enroll(sid, sec);
  const dropOnce   = async (sid, sec) => (await svcCall()).Drop(sid, sec);

  $("#btn-enroll-bench")?.addEventListener("click", () => bench(enrollOnce, "并发选课"));
  $("#btn-drop-bench")?.addEventListener("click", () => bench(dropOnce, "并发退课"));
}

// ---------- 账号：修改密码 ----------
function initAccount() {
  $("#btn-change-pwd")?.addEventListener("click", async () => {
    const oldPwd = $("#oldpwd")?.value || "";
    const newPwd = $("#newpwd")?.value || "";
    if (!oldPwd || !newPwd) return alert("请填写当前密码和新密码");
    if (!sessionToken) return alert("会话未建立或已失效，请先退出并重新登录。");
    const svc = ensureSvcOrToast(); if (!svc) return;
    try {
      await svc.ChangePasswordAuth(sessionToken, oldPwd, newPwd);
      alert("✅ 密码已更新，请使用新密码重新登录。");
      await doLogout();
    } catch (e) { showErr(e); }
  });
}

// ---------- 管理员：删除学生（调用 DeleteStudentAuth） ----------
function initAdminOps() {
  // 只有在 admin 身份下 UI 才会显示按钮/输入框；这里单纯绑定事件即可
  $("#btn-delete-student")?.addEventListener("click", async () => {
    if (!sessionToken) return alert("请先登录");
    if (currentUser?.role !== "admin") return alert("仅管理员可操作");
    const idStr = $("#ds_student")?.value?.trim();
    const sid = idStr ? parseInt(idStr, 10) : 0;
    if (!sid) return alert("请输入要删除的学生ID");

    if (!confirm(`确定删除学生 ${sid} 吗？这会同时删除 users 里的对应账号。`)) return;

    const svc = ensureSvcOrToast(); if (!svc) return;
    try {
      await svc.DeleteStudentAuth(sessionToken, sid);
      alert("🗑️ 已删除");
      // 如果 demo 表里正好有同 id，刷新一下
      await refreshDemo();
    } catch (e) { showErr(e); }
  });
}

// ---------- 入口 ----------
async function boot() {
  $("#btn-login")?.addEventListener("click", doLogin);
  $("#login-pass")?.addEventListener("keydown", (e) => { if (e.key === "Enter") doLogin(); });
  $("#btn-logout")?.addEventListener("click", doLogout);

  initTabs();
  initDemoPanel();
  initTranscript();
  initGPA();
  initSchedule();
  initTuition();
  initEnroll();
  initAccount();
  initAdminOps();   // 新增：管理员删除学生

  try { await waitService(15000); await refreshDemo(); } catch (e) { console.warn(e); }
}
window.addEventListener("DOMContentLoaded", boot);
