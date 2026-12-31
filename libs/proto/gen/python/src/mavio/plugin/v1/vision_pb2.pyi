from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetVisionCapabilitiesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetVisionCapabilitiesResponse(_message.Message):
    __slots__ = ("faces_enabled", "semantic_enabled", "ocr_enabled", "face_model", "semantic_model", "ocr_model", "ort_ready", "execution_provider", "semantic_ready")
    FACES_ENABLED_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_ENABLED_FIELD_NUMBER: _ClassVar[int]
    OCR_ENABLED_FIELD_NUMBER: _ClassVar[int]
    FACE_MODEL_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_MODEL_FIELD_NUMBER: _ClassVar[int]
    OCR_MODEL_FIELD_NUMBER: _ClassVar[int]
    ORT_READY_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_READY_FIELD_NUMBER: _ClassVar[int]
    faces_enabled: bool
    semantic_enabled: bool
    ocr_enabled: bool
    face_model: str
    semantic_model: str
    ocr_model: str
    ort_ready: bool
    execution_provider: str
    semantic_ready: bool
    def __init__(self, faces_enabled: _Optional[bool] = ..., semantic_enabled: _Optional[bool] = ..., ocr_enabled: _Optional[bool] = ..., face_model: _Optional[str] = ..., semantic_model: _Optional[str] = ..., ocr_model: _Optional[str] = ..., ort_ready: _Optional[bool] = ..., execution_provider: _Optional[str] = ..., semantic_ready: _Optional[bool] = ...) -> None: ...

class AnalyzeImageRequest(_message.Message):
    __slots__ = ("item_id", "image_bytes", "detect_faces", "compute_embedding", "extract_ocr")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    IMAGE_BYTES_FIELD_NUMBER: _ClassVar[int]
    DETECT_FACES_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_EMBEDDING_FIELD_NUMBER: _ClassVar[int]
    EXTRACT_OCR_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    image_bytes: bytes
    detect_faces: bool
    compute_embedding: bool
    extract_ocr: bool
    def __init__(self, item_id: _Optional[str] = ..., image_bytes: _Optional[bytes] = ..., detect_faces: _Optional[bool] = ..., compute_embedding: _Optional[bool] = ..., extract_ocr: _Optional[bool] = ...) -> None: ...

class DetectedFace(_message.Message):
    __slots__ = ("x1", "y1", "x2", "y2", "score", "embedding")
    X1_FIELD_NUMBER: _ClassVar[int]
    Y1_FIELD_NUMBER: _ClassVar[int]
    X2_FIELD_NUMBER: _ClassVar[int]
    Y2_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    EMBEDDING_FIELD_NUMBER: _ClassVar[int]
    x1: float
    y1: float
    x2: float
    y2: float
    score: float
    embedding: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, x1: _Optional[float] = ..., y1: _Optional[float] = ..., x2: _Optional[float] = ..., y2: _Optional[float] = ..., score: _Optional[float] = ..., embedding: _Optional[_Iterable[float]] = ...) -> None: ...

class DetectedOcrBox(_message.Message):
    __slots__ = ("x1", "y1", "x2", "y2", "x3", "y3", "x4", "y4", "text", "box_score", "text_score")
    X1_FIELD_NUMBER: _ClassVar[int]
    Y1_FIELD_NUMBER: _ClassVar[int]
    X2_FIELD_NUMBER: _ClassVar[int]
    Y2_FIELD_NUMBER: _ClassVar[int]
    X3_FIELD_NUMBER: _ClassVar[int]
    Y3_FIELD_NUMBER: _ClassVar[int]
    X4_FIELD_NUMBER: _ClassVar[int]
    Y4_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    BOX_SCORE_FIELD_NUMBER: _ClassVar[int]
    TEXT_SCORE_FIELD_NUMBER: _ClassVar[int]
    x1: float
    y1: float
    x2: float
    y2: float
    x3: float
    y3: float
    x4: float
    y4: float
    text: str
    box_score: float
    text_score: float
    def __init__(self, x1: _Optional[float] = ..., y1: _Optional[float] = ..., x2: _Optional[float] = ..., y2: _Optional[float] = ..., x3: _Optional[float] = ..., y3: _Optional[float] = ..., x4: _Optional[float] = ..., y4: _Optional[float] = ..., text: _Optional[str] = ..., box_score: _Optional[float] = ..., text_score: _Optional[float] = ...) -> None: ...

class QuantizedVector(_message.Message):
    __slots__ = ("item_id", "dim", "scale", "quantized", "owner_id")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    DIM_FIELD_NUMBER: _ClassVar[int]
    SCALE_FIELD_NUMBER: _ClassVar[int]
    QUANTIZED_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    dim: int
    scale: float
    quantized: bytes
    owner_id: str
    def __init__(self, item_id: _Optional[str] = ..., dim: _Optional[int] = ..., scale: _Optional[float] = ..., quantized: _Optional[bytes] = ..., owner_id: _Optional[str] = ...) -> None: ...

class AnalyzeImageResponse(_message.Message):
    __slots__ = ("faces", "semantic", "ocr_boxes", "semantic_model")
    FACES_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_FIELD_NUMBER: _ClassVar[int]
    OCR_BOXES_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_MODEL_FIELD_NUMBER: _ClassVar[int]
    faces: _containers.RepeatedCompositeFieldContainer[DetectedFace]
    semantic: QuantizedVector
    ocr_boxes: _containers.RepeatedCompositeFieldContainer[DetectedOcrBox]
    semantic_model: str
    def __init__(self, faces: _Optional[_Iterable[_Union[DetectedFace, _Mapping]]] = ..., semantic: _Optional[_Union[QuantizedVector, _Mapping]] = ..., ocr_boxes: _Optional[_Iterable[_Union[DetectedOcrBox, _Mapping]]] = ..., semantic_model: _Optional[str] = ...) -> None: ...

class EncodeTextRequest(_message.Message):
    __slots__ = ("query", "language")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    query: str
    language: str
    def __init__(self, query: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class EncodeTextResponse(_message.Message):
    __slots__ = ("embedding", "model")
    EMBEDDING_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    embedding: _containers.RepeatedScalarFieldContainer[float]
    model: str
    def __init__(self, embedding: _Optional[_Iterable[float]] = ..., model: _Optional[str] = ...) -> None: ...

class SearchSimilarVectorsRequest(_message.Message):
    __slots__ = ("query_embedding", "seed_item_id", "limit", "min_score", "owner_ids")
    QUERY_EMBEDDING_FIELD_NUMBER: _ClassVar[int]
    SEED_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    MIN_SCORE_FIELD_NUMBER: _ClassVar[int]
    OWNER_IDS_FIELD_NUMBER: _ClassVar[int]
    query_embedding: _containers.RepeatedScalarFieldContainer[float]
    seed_item_id: str
    limit: int
    min_score: float
    owner_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, query_embedding: _Optional[_Iterable[float]] = ..., seed_item_id: _Optional[str] = ..., limit: _Optional[int] = ..., min_score: _Optional[float] = ..., owner_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class VectorMatch(_message.Message):
    __slots__ = ("item_id", "score")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    score: float
    def __init__(self, item_id: _Optional[str] = ..., score: _Optional[float] = ...) -> None: ...

class SearchSimilarVectorsResponse(_message.Message):
    __slots__ = ("matches",)
    MATCHES_FIELD_NUMBER: _ClassVar[int]
    matches: _containers.RepeatedCompositeFieldContainer[VectorMatch]
    def __init__(self, matches: _Optional[_Iterable[_Union[VectorMatch, _Mapping]]] = ...) -> None: ...

class UpsertVectorsRequest(_message.Message):
    __slots__ = ("vectors", "remove_item_ids")
    VECTORS_FIELD_NUMBER: _ClassVar[int]
    REMOVE_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    vectors: _containers.RepeatedCompositeFieldContainer[QuantizedVector]
    remove_item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, vectors: _Optional[_Iterable[_Union[QuantizedVector, _Mapping]]] = ..., remove_item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class UpsertVectorsResponse(_message.Message):
    __slots__ = ("indexed_count",)
    INDEXED_COUNT_FIELD_NUMBER: _ClassVar[int]
    indexed_count: int
    def __init__(self, indexed_count: _Optional[int] = ...) -> None: ...

class FaceVectorInput(_message.Message):
    __slots__ = ("face_id", "person_id", "embedding", "taken_at_unix", "birth_date_unix")
    FACE_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    EMBEDDING_FIELD_NUMBER: _ClassVar[int]
    TAKEN_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    BIRTH_DATE_UNIX_FIELD_NUMBER: _ClassVar[int]
    face_id: str
    person_id: str
    embedding: _containers.RepeatedScalarFieldContainer[float]
    taken_at_unix: int
    birth_date_unix: int
    def __init__(self, face_id: _Optional[str] = ..., person_id: _Optional[str] = ..., embedding: _Optional[_Iterable[float]] = ..., taken_at_unix: _Optional[int] = ..., birth_date_unix: _Optional[int] = ...) -> None: ...

class ClusterFacesRequest(_message.Message):
    __slots__ = ("faces", "max_distance", "min_faces")
    FACES_FIELD_NUMBER: _ClassVar[int]
    MAX_DISTANCE_FIELD_NUMBER: _ClassVar[int]
    MIN_FACES_FIELD_NUMBER: _ClassVar[int]
    faces: _containers.RepeatedCompositeFieldContainer[FaceVectorInput]
    max_distance: float
    min_faces: int
    def __init__(self, faces: _Optional[_Iterable[_Union[FaceVectorInput, _Mapping]]] = ..., max_distance: _Optional[float] = ..., min_faces: _Optional[int] = ...) -> None: ...

class FaceCluster(_message.Message):
    __slots__ = ("person_id", "face_ids")
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    FACE_IDS_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    face_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, person_id: _Optional[str] = ..., face_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ClusterFacesResponse(_message.Message):
    __slots__ = ("clusters",)
    CLUSTERS_FIELD_NUMBER: _ClassVar[int]
    clusters: _containers.RepeatedCompositeFieldContainer[FaceCluster]
    def __init__(self, clusters: _Optional[_Iterable[_Union[FaceCluster, _Mapping]]] = ...) -> None: ...

class ConfigureVisionRequest(_message.Message):
    __slots__ = ("clip_model", "face_model", "ocr_model", "min_face_score", "ocr_max_resolution", "model_ttl_seconds", "prefer_hardware_ep")
    CLIP_MODEL_FIELD_NUMBER: _ClassVar[int]
    FACE_MODEL_FIELD_NUMBER: _ClassVar[int]
    OCR_MODEL_FIELD_NUMBER: _ClassVar[int]
    MIN_FACE_SCORE_FIELD_NUMBER: _ClassVar[int]
    OCR_MAX_RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    MODEL_TTL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    PREFER_HARDWARE_EP_FIELD_NUMBER: _ClassVar[int]
    clip_model: str
    face_model: str
    ocr_model: str
    min_face_score: float
    ocr_max_resolution: int
    model_ttl_seconds: int
    prefer_hardware_ep: bool
    def __init__(self, clip_model: _Optional[str] = ..., face_model: _Optional[str] = ..., ocr_model: _Optional[str] = ..., min_face_score: _Optional[float] = ..., ocr_max_resolution: _Optional[int] = ..., model_ttl_seconds: _Optional[int] = ..., prefer_hardware_ep: _Optional[bool] = ...) -> None: ...

class ConfigureVisionResponse(_message.Message):
    __slots__ = ("capabilities",)
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    capabilities: GetVisionCapabilitiesResponse
    def __init__(self, capabilities: _Optional[_Union[GetVisionCapabilitiesResponse, _Mapping]] = ...) -> None: ...
