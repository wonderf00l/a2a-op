    ARG BASE_IMAGE=portal.works.prod.sbt:8999/sbt/ci90000459_slo/slo/container-8-ubi-sbt@sha256:199d774e11ad7614131de25bb12977231c8a4541099d9c89f7336309adea2136
FROM ${BASE_IMAGE}
WORKDIR /

COPY bh/manager .

RUN chmod 554 ./manager \
    && chown 10001 ./manager

USER 10001:10001

ENTRYPOINT ["/manager"]
