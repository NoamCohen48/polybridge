# The hello provider as a container image, for the docker adapter:
#   docker build -f examples/hello-python-sdk/Dockerfile -t hello-provider .   (from the repo root)
#   polybridge add hello docker hello-provider --mount "$PWD:$PWD"
FROM ghcr.io/astral-sh/uv:python3.13-bookworm-slim
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_PYTHON_DOWNLOADS=never
# Same layout as the repo: pyproject.toml points at the SDK as ../../sdk/python.
COPY sdk/python /src/sdk/python
COPY examples/hello-python-sdk /src/examples/hello-python-sdk
WORKDIR /src/examples/hello-python-sdk
RUN uv sync --frozen --no-dev --no-editable
ENV PATH=/src/examples/hello-python-sdk/.venv/bin:$PATH PYTHONUNBUFFERED=1
ENTRYPOINT ["hello-provider"]
