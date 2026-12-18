from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetSchemaRequest(_message.Message):
    __slots__ = ("protocol_version",)
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    protocol_version: str
    def __init__(self, protocol_version: _Optional[str] = ...) -> None: ...

class GetSchemaResponse(_message.Message):
    __slots__ = ("protocol_version", "schema", "capabilities", "diagnostics", "provider_name", "provider_version")
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_VERSION_FIELD_NUMBER: _ClassVar[int]
    protocol_version: str
    schema: Schema
    capabilities: Capabilities
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    provider_name: str
    provider_version: str
    def __init__(self, protocol_version: _Optional[str] = ..., schema: _Optional[_Union[Schema, _Mapping]] = ..., capabilities: _Optional[_Union[Capabilities, _Mapping]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., provider_name: _Optional[str] = ..., provider_version: _Optional[str] = ...) -> None: ...

class Capabilities(_message.Message):
    __slots__ = ("import_resource", "validate_config")
    IMPORT_RESOURCE_FIELD_NUMBER: _ClassVar[int]
    VALIDATE_CONFIG_FIELD_NUMBER: _ClassVar[int]
    import_resource: bool
    validate_config: bool
    def __init__(self, import_resource: _Optional[bool] = ..., validate_config: _Optional[bool] = ...) -> None: ...

class Schema(_message.Message):
    __slots__ = ("provider", "resources", "data_sources")
    class ResourcesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: ResourceSchema
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[ResourceSchema, _Mapping]] = ...) -> None: ...
    class DataSourcesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: ResourceSchema
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[ResourceSchema, _Mapping]] = ...) -> None: ...
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    RESOURCES_FIELD_NUMBER: _ClassVar[int]
    DATA_SOURCES_FIELD_NUMBER: _ClassVar[int]
    provider: Block
    resources: _containers.MessageMap[str, ResourceSchema]
    data_sources: _containers.MessageMap[str, ResourceSchema]
    def __init__(self, provider: _Optional[_Union[Block, _Mapping]] = ..., resources: _Optional[_Mapping[str, ResourceSchema]] = ..., data_sources: _Optional[_Mapping[str, ResourceSchema]] = ...) -> None: ...

class ResourceSchema(_message.Message):
    __slots__ = ("version", "description", "block", "custom_plan", "timeouts", "state_upgrade_versions")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    BLOCK_FIELD_NUMBER: _ClassVar[int]
    CUSTOM_PLAN_FIELD_NUMBER: _ClassVar[int]
    TIMEOUTS_FIELD_NUMBER: _ClassVar[int]
    STATE_UPGRADE_VERSIONS_FIELD_NUMBER: _ClassVar[int]
    version: int
    description: str
    block: Block
    custom_plan: bool
    timeouts: Timeouts
    state_upgrade_versions: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, version: _Optional[int] = ..., description: _Optional[str] = ..., block: _Optional[_Union[Block, _Mapping]] = ..., custom_plan: _Optional[bool] = ..., timeouts: _Optional[_Union[Timeouts, _Mapping]] = ..., state_upgrade_versions: _Optional[_Iterable[int]] = ...) -> None: ...

class Timeouts(_message.Message):
    __slots__ = ("create", "read", "update", "delete")
    CREATE_FIELD_NUMBER: _ClassVar[int]
    READ_FIELD_NUMBER: _ClassVar[int]
    UPDATE_FIELD_NUMBER: _ClassVar[int]
    DELETE_FIELD_NUMBER: _ClassVar[int]
    create: str
    read: str
    update: str
    delete: str
    def __init__(self, create: _Optional[str] = ..., read: _Optional[str] = ..., update: _Optional[str] = ..., delete: _Optional[str] = ...) -> None: ...

class Block(_message.Message):
    __slots__ = ("attributes", "rules")
    class AttributesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Attribute
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Attribute, _Mapping]] = ...) -> None: ...
    ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    RULES_FIELD_NUMBER: _ClassVar[int]
    attributes: _containers.MessageMap[str, Attribute]
    rules: _containers.RepeatedCompositeFieldContainer[ConfigRule]
    def __init__(self, attributes: _Optional[_Mapping[str, Attribute]] = ..., rules: _Optional[_Iterable[_Union[ConfigRule, _Mapping]]] = ...) -> None: ...

class ConfigRule(_message.Message):
    __slots__ = ("kind", "attributes")
    class Kind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        KIND_UNSPECIFIED: _ClassVar[ConfigRule.Kind]
        KIND_CONFLICTING: _ClassVar[ConfigRule.Kind]
        KIND_REQUIRED_TOGETHER: _ClassVar[ConfigRule.Kind]
        KIND_AT_LEAST_ONE_OF: _ClassVar[ConfigRule.Kind]
        KIND_EXACTLY_ONE_OF: _ClassVar[ConfigRule.Kind]
    KIND_UNSPECIFIED: ConfigRule.Kind
    KIND_CONFLICTING: ConfigRule.Kind
    KIND_REQUIRED_TOGETHER: ConfigRule.Kind
    KIND_AT_LEAST_ONE_OF: ConfigRule.Kind
    KIND_EXACTLY_ONE_OF: ConfigRule.Kind
    KIND_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    kind: ConfigRule.Kind
    attributes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, kind: _Optional[_Union[ConfigRule.Kind, str]] = ..., attributes: _Optional[_Iterable[str]] = ...) -> None: ...

class Attribute(_message.Message):
    __slots__ = ("type", "nested", "description", "required", "optional", "computed", "sensitive", "deprecation_message", "plan", "validators", "default_value", "element_validators")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    NESTED_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    OPTIONAL_FIELD_NUMBER: _ClassVar[int]
    COMPUTED_FIELD_NUMBER: _ClassVar[int]
    SENSITIVE_FIELD_NUMBER: _ClassVar[int]
    DEPRECATION_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    VALIDATORS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_VALUE_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_VALIDATORS_FIELD_NUMBER: _ClassVar[int]
    type: Type
    nested: NestedAttributes
    description: str
    required: bool
    optional: bool
    computed: bool
    sensitive: bool
    deprecation_message: str
    plan: PlanHints
    validators: _containers.RepeatedCompositeFieldContainer[Validator]
    default_value: bytes
    element_validators: _containers.RepeatedCompositeFieldContainer[Validator]
    def __init__(self, type: _Optional[_Union[Type, _Mapping]] = ..., nested: _Optional[_Union[NestedAttributes, _Mapping]] = ..., description: _Optional[str] = ..., required: _Optional[bool] = ..., optional: _Optional[bool] = ..., computed: _Optional[bool] = ..., sensitive: _Optional[bool] = ..., deprecation_message: _Optional[str] = ..., plan: _Optional[_Union[PlanHints, _Mapping]] = ..., validators: _Optional[_Iterable[_Union[Validator, _Mapping]]] = ..., default_value: _Optional[bytes] = ..., element_validators: _Optional[_Iterable[_Union[Validator, _Mapping]]] = ...) -> None: ...

class Validator(_message.Message):
    __slots__ = ("length", "pattern", "one_of", "range", "integer", "size")
    class Length(_message.Message):
        __slots__ = ("min", "max")
        MIN_FIELD_NUMBER: _ClassVar[int]
        MAX_FIELD_NUMBER: _ClassVar[int]
        min: int
        max: int
        def __init__(self, min: _Optional[int] = ..., max: _Optional[int] = ...) -> None: ...
    class Pattern(_message.Message):
        __slots__ = ("regex", "message")
        REGEX_FIELD_NUMBER: _ClassVar[int]
        MESSAGE_FIELD_NUMBER: _ClassVar[int]
        regex: str
        message: str
        def __init__(self, regex: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...
    class OneOf(_message.Message):
        __slots__ = ("values",)
        VALUES_FIELD_NUMBER: _ClassVar[int]
        values: _containers.RepeatedScalarFieldContainer[str]
        def __init__(self, values: _Optional[_Iterable[str]] = ...) -> None: ...
    class Range(_message.Message):
        __slots__ = ("min", "max")
        MIN_FIELD_NUMBER: _ClassVar[int]
        MAX_FIELD_NUMBER: _ClassVar[int]
        min: str
        max: str
        def __init__(self, min: _Optional[str] = ..., max: _Optional[str] = ...) -> None: ...
    class Integer(_message.Message):
        __slots__ = ()
        def __init__(self) -> None: ...
    class Size(_message.Message):
        __slots__ = ("min", "max")
        MIN_FIELD_NUMBER: _ClassVar[int]
        MAX_FIELD_NUMBER: _ClassVar[int]
        min: int
        max: int
        def __init__(self, min: _Optional[int] = ..., max: _Optional[int] = ...) -> None: ...
    LENGTH_FIELD_NUMBER: _ClassVar[int]
    PATTERN_FIELD_NUMBER: _ClassVar[int]
    ONE_OF_FIELD_NUMBER: _ClassVar[int]
    RANGE_FIELD_NUMBER: _ClassVar[int]
    INTEGER_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    length: Validator.Length
    pattern: Validator.Pattern
    one_of: Validator.OneOf
    range: Validator.Range
    integer: Validator.Integer
    size: Validator.Size
    def __init__(self, length: _Optional[_Union[Validator.Length, _Mapping]] = ..., pattern: _Optional[_Union[Validator.Pattern, _Mapping]] = ..., one_of: _Optional[_Union[Validator.OneOf, _Mapping]] = ..., range: _Optional[_Union[Validator.Range, _Mapping]] = ..., integer: _Optional[_Union[Validator.Integer, _Mapping]] = ..., size: _Optional[_Union[Validator.Size, _Mapping]] = ...) -> None: ...

class NestedAttributes(_message.Message):
    __slots__ = ("nesting", "attributes")
    class Nesting(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        NESTING_UNSPECIFIED: _ClassVar[NestedAttributes.Nesting]
        NESTING_SINGLE: _ClassVar[NestedAttributes.Nesting]
        NESTING_LIST: _ClassVar[NestedAttributes.Nesting]
        NESTING_SET: _ClassVar[NestedAttributes.Nesting]
        NESTING_MAP: _ClassVar[NestedAttributes.Nesting]
    NESTING_UNSPECIFIED: NestedAttributes.Nesting
    NESTING_SINGLE: NestedAttributes.Nesting
    NESTING_LIST: NestedAttributes.Nesting
    NESTING_SET: NestedAttributes.Nesting
    NESTING_MAP: NestedAttributes.Nesting
    class AttributesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Attribute
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Attribute, _Mapping]] = ...) -> None: ...
    NESTING_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    nesting: NestedAttributes.Nesting
    attributes: _containers.MessageMap[str, Attribute]
    def __init__(self, nesting: _Optional[_Union[NestedAttributes.Nesting, str]] = ..., attributes: _Optional[_Mapping[str, Attribute]] = ...) -> None: ...

class PlanHints(_message.Message):
    __slots__ = ("requires_replace", "use_state_for_unknown")
    REQUIRES_REPLACE_FIELD_NUMBER: _ClassVar[int]
    USE_STATE_FOR_UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    requires_replace: bool
    use_state_for_unknown: bool
    def __init__(self, requires_replace: _Optional[bool] = ..., use_state_for_unknown: _Optional[bool] = ...) -> None: ...

class Type(_message.Message):
    __slots__ = ("primitive", "list", "set", "map", "object")
    class Primitive(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        PRIMITIVE_UNSPECIFIED: _ClassVar[Type.Primitive]
        PRIMITIVE_STRING: _ClassVar[Type.Primitive]
        PRIMITIVE_NUMBER: _ClassVar[Type.Primitive]
        PRIMITIVE_BOOL: _ClassVar[Type.Primitive]
    PRIMITIVE_UNSPECIFIED: Type.Primitive
    PRIMITIVE_STRING: Type.Primitive
    PRIMITIVE_NUMBER: Type.Primitive
    PRIMITIVE_BOOL: Type.Primitive
    class Object(_message.Message):
        __slots__ = ("attributes",)
        class AttributesEntry(_message.Message):
            __slots__ = ("key", "value")
            KEY_FIELD_NUMBER: _ClassVar[int]
            VALUE_FIELD_NUMBER: _ClassVar[int]
            key: str
            value: Type
            def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Type, _Mapping]] = ...) -> None: ...
        ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
        attributes: _containers.MessageMap[str, Type]
        def __init__(self, attributes: _Optional[_Mapping[str, Type]] = ...) -> None: ...
    PRIMITIVE_FIELD_NUMBER: _ClassVar[int]
    LIST_FIELD_NUMBER: _ClassVar[int]
    SET_FIELD_NUMBER: _ClassVar[int]
    MAP_FIELD_NUMBER: _ClassVar[int]
    OBJECT_FIELD_NUMBER: _ClassVar[int]
    primitive: Type.Primitive
    list: Type
    set: Type
    map: Type
    object: Type.Object
    def __init__(self, primitive: _Optional[_Union[Type.Primitive, str]] = ..., list: _Optional[_Union[Type, _Mapping]] = ..., set: _Optional[_Union[Type, _Mapping]] = ..., map: _Optional[_Union[Type, _Mapping]] = ..., object: _Optional[_Union[Type.Object, _Mapping]] = ...) -> None: ...

class Path(_message.Message):
    __slots__ = ("steps",)
    class Step(_message.Message):
        __slots__ = ("attribute", "key", "index")
        ATTRIBUTE_FIELD_NUMBER: _ClassVar[int]
        KEY_FIELD_NUMBER: _ClassVar[int]
        INDEX_FIELD_NUMBER: _ClassVar[int]
        attribute: str
        key: str
        index: int
        def __init__(self, attribute: _Optional[str] = ..., key: _Optional[str] = ..., index: _Optional[int] = ...) -> None: ...
    STEPS_FIELD_NUMBER: _ClassVar[int]
    steps: _containers.RepeatedCompositeFieldContainer[Path.Step]
    def __init__(self, steps: _Optional[_Iterable[_Union[Path.Step, _Mapping]]] = ...) -> None: ...

class Diagnostic(_message.Message):
    __slots__ = ("severity", "summary", "detail", "attribute")
    class Severity(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        SEVERITY_UNSPECIFIED: _ClassVar[Diagnostic.Severity]
        SEVERITY_ERROR: _ClassVar[Diagnostic.Severity]
        SEVERITY_WARNING: _ClassVar[Diagnostic.Severity]
    SEVERITY_UNSPECIFIED: Diagnostic.Severity
    SEVERITY_ERROR: Diagnostic.Severity
    SEVERITY_WARNING: Diagnostic.Severity
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTE_FIELD_NUMBER: _ClassVar[int]
    severity: Diagnostic.Severity
    summary: str
    detail: str
    attribute: Path
    def __init__(self, severity: _Optional[_Union[Diagnostic.Severity, str]] = ..., summary: _Optional[str] = ..., detail: _Optional[str] = ..., attribute: _Optional[_Union[Path, _Mapping]] = ...) -> None: ...

class ConfigureProviderRequest(_message.Message):
    __slots__ = ("config", "unknown", "terraform_version")
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    TERRAFORM_VERSION_FIELD_NUMBER: _ClassVar[int]
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    terraform_version: str
    def __init__(self, config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ..., terraform_version: _Optional[str] = ...) -> None: ...

class ConfigureProviderResponse(_message.Message):
    __slots__ = ("diagnostics",)
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class UpgradeResourceStateRequest(_message.Message):
    __slots__ = ("type", "prior_version", "prior_state")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_VERSION_FIELD_NUMBER: _ClassVar[int]
    PRIOR_STATE_FIELD_NUMBER: _ClassVar[int]
    type: str
    prior_version: int
    prior_state: bytes
    def __init__(self, type: _Optional[str] = ..., prior_version: _Optional[int] = ..., prior_state: _Optional[bytes] = ...) -> None: ...

class UpgradeResourceStateResponse(_message.Message):
    __slots__ = ("state", "diagnostics")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    state: bytes
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, state: _Optional[bytes] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class CreateResourceRequest(_message.Message):
    __slots__ = ("type", "planned", "config", "unknown")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    type: str
    planned: bytes
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    def __init__(self, type: _Optional[str] = ..., planned: _Optional[bytes] = ..., config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ...) -> None: ...

class CreateResourceResponse(_message.Message):
    __slots__ = ("state", "diagnostics", "private")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    state: bytes
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    private: bytes
    def __init__(self, state: _Optional[bytes] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., private: _Optional[bytes] = ...) -> None: ...

class ReadResourceRequest(_message.Message):
    __slots__ = ("type", "state", "private")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    type: str
    state: bytes
    private: bytes
    def __init__(self, type: _Optional[str] = ..., state: _Optional[bytes] = ..., private: _Optional[bytes] = ...) -> None: ...

class ReadResourceResponse(_message.Message):
    __slots__ = ("not_found", "state", "diagnostics", "private")
    NOT_FOUND_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    not_found: bool
    state: bytes
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    private: bytes
    def __init__(self, not_found: _Optional[bool] = ..., state: _Optional[bytes] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., private: _Optional[bytes] = ...) -> None: ...

class UpdateResourceRequest(_message.Message):
    __slots__ = ("type", "prior", "planned", "config", "unknown", "private")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_FIELD_NUMBER: _ClassVar[int]
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    type: str
    prior: bytes
    planned: bytes
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    private: bytes
    def __init__(self, type: _Optional[str] = ..., prior: _Optional[bytes] = ..., planned: _Optional[bytes] = ..., config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ..., private: _Optional[bytes] = ...) -> None: ...

class UpdateResourceResponse(_message.Message):
    __slots__ = ("state", "diagnostics", "private")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    state: bytes
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    private: bytes
    def __init__(self, state: _Optional[bytes] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., private: _Optional[bytes] = ...) -> None: ...

class DeleteResourceRequest(_message.Message):
    __slots__ = ("type", "prior", "private")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    type: str
    prior: bytes
    private: bytes
    def __init__(self, type: _Optional[str] = ..., prior: _Optional[bytes] = ..., private: _Optional[bytes] = ...) -> None: ...

class DeleteResourceResponse(_message.Message):
    __slots__ = ("diagnostics",)
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class ImportResourceRequest(_message.Message):
    __slots__ = ("type", "id")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    type: str
    id: str
    def __init__(self, type: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class ImportResourceResponse(_message.Message):
    __slots__ = ("state", "diagnostics", "private")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    state: bytes
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    private: bytes
    def __init__(self, state: _Optional[bytes] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., private: _Optional[bytes] = ...) -> None: ...

class ReadDataSourceRequest(_message.Message):
    __slots__ = ("type", "config", "unknown")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    type: str
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    def __init__(self, type: _Optional[str] = ..., config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ...) -> None: ...

class ReadDataSourceResponse(_message.Message):
    __slots__ = ("state", "diagnostics")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    state: bytes
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, state: _Optional[bytes] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class ValidateProviderConfigRequest(_message.Message):
    __slots__ = ("config", "unknown")
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    def __init__(self, config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ...) -> None: ...

class ValidateProviderConfigResponse(_message.Message):
    __slots__ = ("diagnostics",)
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class ValidateResourceConfigRequest(_message.Message):
    __slots__ = ("type", "config", "unknown")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    type: str
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    def __init__(self, type: _Optional[str] = ..., config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ...) -> None: ...

class ValidateResourceConfigResponse(_message.Message):
    __slots__ = ("diagnostics",)
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class ValidateDataSourceConfigRequest(_message.Message):
    __slots__ = ("type", "config", "unknown")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    type: str
    config: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    def __init__(self, type: _Optional[str] = ..., config: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ...) -> None: ...

class ValidateDataSourceConfigResponse(_message.Message):
    __slots__ = ("diagnostics",)
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class PlanResourceRequest(_message.Message):
    __slots__ = ("type", "prior", "proposed", "proposed_unknown", "config", "config_unknown", "private")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_FIELD_NUMBER: _ClassVar[int]
    PROPOSED_FIELD_NUMBER: _ClassVar[int]
    PROPOSED_UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    CONFIG_UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_FIELD_NUMBER: _ClassVar[int]
    type: str
    prior: bytes
    proposed: bytes
    proposed_unknown: _containers.RepeatedCompositeFieldContainer[Path]
    config: bytes
    config_unknown: _containers.RepeatedCompositeFieldContainer[Path]
    private: bytes
    def __init__(self, type: _Optional[str] = ..., prior: _Optional[bytes] = ..., proposed: _Optional[bytes] = ..., proposed_unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ..., config: _Optional[bytes] = ..., config_unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ..., private: _Optional[bytes] = ...) -> None: ...

class PlanResourceResponse(_message.Message):
    __slots__ = ("planned", "unknown", "requires_replace", "diagnostics")
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_REPLACE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    planned: bytes
    unknown: _containers.RepeatedCompositeFieldContainer[Path]
    requires_replace: _containers.RepeatedCompositeFieldContainer[Path]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, planned: _Optional[bytes] = ..., unknown: _Optional[_Iterable[_Union[Path, _Mapping]]] = ..., requires_replace: _Optional[_Iterable[_Union[Path, _Mapping]]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...
