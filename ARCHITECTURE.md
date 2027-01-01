# Architecture

One container, two layers. The bootstrap runs container PID 1, builds the tenant's
environment, and spawns its entrypoint with dropped capabilities as PID 1 of the
*nested* namespace:

```mermaid
---
config:
  layout: elk
---
flowchart LR
    admin ~~~ container ~~~ out_tenant

    exec_admin --> container
    exec_tenant --> tenant

    ssh --> tenant
    http --> tenant
    other --> tenant

    subgraph admin[Admin user]
      exec_admin(["exec bash/sh"])
      exec_tenant(["exec vesselbox-tenant"])
    end

    subgraph container["Container · Supervisor (SYS_ADMIN · seccomp · read-only)"]

        supervisor["vesselbox-init (Supervisor)"]
        lxcfs["lxcfs (SYS_PTRACE)"]

        subgraph tenant["Tenant · Mount / PID / Cgroup Namespaces · Dropped Caps"]
            systemd["Init / systemd (PID 1)"]
            sshd
            user_services["User Services"]
            ai_agents["AI Agents"]
        end

        dind["dind (NET_ADMIN)\ndockerd + API proxy + runtime shim"]
        storage[("Persistent Volume (/tenant)")]

        supervisor --> tenant
        supervisor --> dind
        supervisor --> lxcfs
        lxcfs --> tenant
        dind --> tenant

        systemd --> sshd
        systemd --> user_services
        systemd --> ai_agents

        storage --- tenant
        
    end

    subgraph out_tenant[External User]
      ssh([ssh])
      http([http])
      other([other])
    end
```
