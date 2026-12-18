import importlib.metadata

from polybridge import Provider
from polybridge.provider import _distribution_version


def test_name_and_explicit_version_are_reported():
    resp = Provider("hello", version="1.2.3").schema()
    assert (resp.provider_name, resp.provider_version) == ("hello", "1.2.3")


def test_version_defaults_to_the_distribution_of_the_calling_module():
    assert _distribution_version("grpc._channel") == importlib.metadata.version("grpcio")
    # editable install: found by the distribution's name
    assert _distribution_version("polybridge.provider") == importlib.metadata.version("polybridge")
    assert _distribution_version("no_such_module") is None
    assert _distribution_version("") is None


def test_unpackaged_module_reports_no_version():
    resp = Provider("hello").schema()  # this test module belongs to no installed distribution
    assert resp.provider_version == ""
