# A pretend server: Ubuntu with systemd running as the first process and a normal user who may use sudo.
# Only for rehearse.sh. The real thing does not use Docker.
ARG UBUNTU=24.04
FROM ubuntu:${UBUNTU}

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      systemd systemd-sysv dbus sudo iproute2 ca-certificates curl python3 tzdata \
 && rm -rf /var/lib/apt/lists/*

RUN useradd --create-home --shell /bin/bash asha \
 && echo 'asha ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/asha \
 && chmod 440 /etc/sudoers.d/asha

STOPSIGNAL SIGRTMIN+3
# systemd needs to write to its own (private) control group, which Docker mounts read-only.
CMD ["/bin/sh", "-c", "mount -o remount,rw /sys/fs/cgroup && exec /sbin/init"]
