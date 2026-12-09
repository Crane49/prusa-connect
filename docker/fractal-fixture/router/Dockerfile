# The router of one site of the Fractal test tree: iptables for the rules,
# tcpdump to read what the rules dropped, and fence to drive both. See fence
# for what it does.
FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f

RUN apk add --no-cache iptables tcpdump

COPY --chmod=0755 fence /usr/local/bin/fence

# Root, with NET_ADMIN and no other capability, which the compose file grants:
# iptables refuses to write the rules of the network namespace otherwise. The
# namespace is this container's own, so the rules reach no other.
ENTRYPOINT ["/usr/local/bin/fence", "start"]
