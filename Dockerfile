FROM portal.works.prod.sbt:8999/sbt_docker/ci90000182_sydevops/images_hub/sberlinux-9-x86_64-minimal:9.6.2-640_20251101.0
WORKDIR /
COPY manager .
USER 65532:65532

ENTRYPOINT ["/manager"]
