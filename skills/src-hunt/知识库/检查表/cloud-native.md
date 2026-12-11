# 覆盖检查：云原生（阶段二按需加载）

> 仅在用户要求"做覆盖检查"且目标涉及容器/K8s/云环境时读取。阶段一不加载。
>
> **前置约束**：容器逃逸到宿主机、K8s 集群提权属横向移动范畴，须在授权范围内（SKILL.md 铁律 #5）；测试中创建的容器/Pod/服务测后必须清理（铁律 #6）。

## 容器逃逸

- [ ] Docker 2375 远程 API 未授权（`curl :2375/version` / `:2375/containers/json`）
- [ ] `docker.sock` 挂载到容器内 → 通过 socket 控制 dockerd → 启动特权容器逃逸
- [ ] `--privileged` 特权容器 → 挂载宿主 cgroup/设备逃逸（`mkdir /tmp/cgrp; mount -t cgroup ...`）
- [ ] `CAP_SYS_ADMIN` capability → 逃逸（cgroup release_agent 技术）
- [ ] 挂载宿主文件系统（`-v /:/mnt`）→ 读写宿主文件 → 写 SSH key / crontab
- [ ] 内核漏洞逃逸（DirtyCow / DirtyPipe 在容器内利用，容器与宿主共享内核）
- [ ] CVE-2019-5736 runc 逃逸（覆盖宿主 runc 二进制 → 下次容器启动执行恶意代码）
- [ ] CVE-2022-0185 namespace 逃逸（fsconfig 整数溢出 → CAP_SYS_USER 触发）
- [ ] 容器内 `capsh --print` 检查 capability 集合
- [ ] `cat /proc/1/status` 检查 Seccomp/AppArmor 是否禁用

## Kubernetes

- [ ] API Server 6443 未授权（`--anonymous-auth=true` + RBAC 允许 anonymous）
- [ ] API Server 8080 未授权（insecure-port 旧版本默认开放）
- [ ] kubelet 10250 未授权（`/pods` / `/exec` / `/run` 接口）
- [ ] etcd 2379 未授权（`etcdctl get / --prefix` 读取集群配置 + Secret）
- [ ] Dashboard 未授权 token（默认 Service Account 令牌登录）
- [ ] `kubectl exec` 命令执行（获取 Pod shell）
- [ ] Service Account token 泄露 → `/var/run/secrets/kubernetes.io/serviceaccount/token`
- [ ] RBAC 配置错误（cluster-admin 过度授权 / create pods 权限 → 逃逸）
- [ ] Pod 创建逃逸（`hostPath: /` / `hostNetwork: true` / `privileged: true`）
- [ ] ConfigMap / Secret 明文存储敏感信息（`kubectl get secrets -o yaml`）
- [ ] Metrics Server 未授权（`/metrics` 泄露集群资源信息）
- [ ] kube-proxy 配置泄露 / kubeconfig 文件泄露（`~/.kube/config`）
- [ ] `kubectl auth can-i --list` 枚举当前 SA 可执行操作

## 云服务

- [ ] 元数据 SSRF（`169.254.169.254` AWS/腾讯 / `100.100.100.200` 阿里云）
- [ ] 元数据 SSRF 获取 IAM 临时凭证（AWS：`/latest/meta-data/iam/security-credentials/角色名`）
- [ ] 阿里云 STS 临时凭证泄露（环境变量 `ALIBABA_CLOUD_ACCESS_KEY_ID/SECRET`）
- [ ] AWS IAM 凭据泄露（`~/.aws/credentials` / `~/.aws/config`）
- [ ] OSS / COS / S3 桶公开读写（匿名 `PutObject` / `GetObject`）
- [ ] 桶列举权限（`ListObjects` → 枚举所有对象）
- [ ] 云函数（Lambda/Function Compute）未授权触发
- [ ] Serverless 环境变量泄露（函数配置中的 AK/SK / 数据库密码）
- [ ] 云盘快照泄露（快照权限配置错误 → 跨账号恢复）
- [ ] 安全组配置错误（`0.0.0.0/0` 开放 22/3389/3306/6379/2375/6443 等敏感端口）
- [ ] IMDSv1 未强制升级到 IMDSv2（SSRF 可获取元数据）
- [ ] 云上自建服务未授权（云服务器上的 Redis/ES/MongoDB 暴露公网）
