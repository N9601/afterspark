FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/...

# docker build --target practice: the practice apps, for trying Afterspark out
FROM scratch AS practice
COPY --from=build /out/practice /practice
USER 65534
ENTRYPOINT ["/practice"]

# The default image
FROM scratch
COPY --from=build /out/afterspark /afterspark
USER 65534
ENTRYPOINT ["/afterspark"]
