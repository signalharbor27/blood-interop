package main

import (
	_ "embed"
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

//go:embed interop.desc.pb
var interopDescriptorSetBytes []byte

// interopSchema loads the canonical FileDescriptorSet exported directly from
// proto/interop/v1/interop.proto via `bproto export --descriptor-out`, eliminating
// manually copied field numbers in Go.
var interopSchema = mustLoadInteropSchema()

func mustLoadInteropSchema() protoreflect.FileDescriptor {
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(interopDescriptorSetBytes, &fds); err != nil {
		panic(fmt.Sprintf("unmarshal interop.desc.pb: %v", err))
	}
	files, err := protodesc.NewFiles(&fds)
	if err != nil {
		panic(fmt.Sprintf("protodesc.NewFiles: %v", err))
	}
	fd, err := files.FindFileByPath("interop/v1/interop.proto")
	if err != nil {
		panic(fmt.Sprintf("find interop/v1/interop.proto: %v", err))
	}
	return fd
}

func newMsg(name string) *dynamicpb.Message {
	return dynamicpb.NewMessage(interopSchema.Messages().ByName(protoreflect.Name(name)))
}

func setField(m *dynamicpb.Message, field string, v protoreflect.Value) {
	m.Set(m.Descriptor().Fields().ByName(protoreflect.Name(field)), v)
}

func getField(m *dynamicpb.Message, field string) protoreflect.Value {
	return m.Get(m.Descriptor().Fields().ByName(protoreflect.Name(field)))
}
