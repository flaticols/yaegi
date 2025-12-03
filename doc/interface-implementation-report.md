# How Yaegi Handles Interface Implementation for Interpreted Types

## Executive Summary

This report explains how Yaegi (a Go interpreter) enables interpreted types (like a custom `writer` struct) to implement runtime interfaces (like `io.Writer`) and be used with compiled functions (like `fmt.Fprint`). The key mechanism is the **interface wrapper pattern** combined with **valueInterface** wrapping.

## The Problem

When you define a type in interpreted Go code and implement methods on it, that type exists only in the interpreter's type system. When you pass this to a compiled function like `fmt.Fprint(w io.Writer, ...)`, Go's runtime needs to:

1. Verify that `w` implements the `io.Writer` interface
2. Call the `Write([]byte) (int, error)` method on `w`

However, the interpreted `writer` struct is **not** a native Go type - it's a `reflect.Value` wrapper managed by Yaegi. So how does Yaegi make this work?

## Test Case

Here's the exact case from the problem statement:

```go
package main

import "fmt"

type writer struct {
	written []byte
}

func (w *writer) Write(p []byte) (n int, err error) {
	w.written = p
	return len(p), nil
}

func main() {
	w := new(writer)
	fmt.Fprint(w, "gi")  // This works! But how?
	print(string(w.written))
}
// Output: gi
```

**The Answer**: When `w` (an interpreted `*writer`) is passed to `fmt.Fprint(w io.Writer, ...)`:

1. Yaegi's type checker sees the conversion from `*writer` to `io.Writer`
2. It calls `genInterfaceWrapper(n, reflect.TypeOf((*io.Writer)(nil)).Elem())` 
3. This creates an instance of `_io_Writer` (the pre-generated wrapper struct)
4. The `IValue` field is set to the `*writer` instance
5. The `WWrite` field is set to a function that calls the interpreted `Write` method
6. This `_io_Writer` instance is passed to `fmt.Fprint`
7. When `fmt.Fprint` calls `Write()`, it calls the compiled `_io_Writer.Write()` method
8. That method delegates to `WWrite`, which calls the interpreted method
9. The interpreted method executes, setting `w.written = "gi"`
10. Success!

## The Solution: Three-Layer Architecture

### 1. The valueInterface Wrapper

**Location**: `interp/run.go`

```go
type valueInterface struct {
	node  *node          // Points to the AST node with type info
	value reflect.Value  // The actual interpreted value
}
```

This wrapper serves as a bridge between:
- The interpreter's type system (via `node` and its `*itype`)
- Go's reflection system (via `value`)

When an interpreted value is converted to an interface, Yaegi wraps it in `valueInterface` to preserve its interpreted type information.

### 2. The Interface Wrapper Struct

**Location**: `stdlib/go1_21_io.go` (and other stdlib files)

When an interpreted type needs to satisfy a compiled interface (like `io.Writer`), Yaegi uses a **pre-generated wrapper struct**. For `io.Writer`, the wrapper is defined as:

```go
// _io_Writer is an interface wrapper for Writer type
type _io_Writer struct {
	IValue interface{}
	WWrite func(p []byte) (n int, err error)
}

func (W _io_Writer) Write(p []byte) (n int, err error) { 
	return W.WWrite(p) 
}
```

The wrapper:
- **IValue**: Holds the concrete interpreted value (Field 0)
- **WWrite**: Holds a function value with the receiver already bound (Field 1)
- **Write method**: Delegates to WWrite, making `_io_Writer` implement `io.Writer`

This wrapper struct **actually implements** the interface at compile time! The `Write` method on the wrapper simply calls the function stored in `WWrite`.

### 3. Method Lookup and Binding

**Location**: `interp/run.go`, functions `genInterfaceWrapper()` and `methodByName()`

For each method in the interface:

1. **Lookup**: Find the method in the interpreted type
   - Check `n.typ.lookupMethod(name)` for interpreted methods
   - Check `n.typ.lookupBinMethod(name)` for embedded binary methods

2. **Bind**: Create a function wrapper with the receiver bound
   - Use `genFunctionWrapper()` to create a callable function
   - Set the receiver using the `receiver` struct
   - Store in the appropriate wrapper field

3. **Handle embedded interfaces**: Recursively search through `valueInterface` embeddings

## Execution Flow

Let's trace what happens when you call `fmt.Fprint(w, "gi")`:

```
┌─────────────────────────────────────────────────────────────────────┐
│ Interpreted Code                                                    │
│                                                                      │
│  type writer struct { written []byte }                              │
│  func (w *writer) Write(p []byte) (int, error) { ... }              │
│                                                                      │
│  w := new(writer)                                                    │
│  fmt.Fprint(w, "gi")  ◄── Needs conversion to io.Writer             │
└─────────────────────────────────────────────────────────────────────┘
                              │
                              │ genInterfaceWrapper()
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ Wrapper Creation (at runtime)                                       │
│                                                                      │
│  _io_Writer{                                                        │
│    IValue: <reflect.Value of *writer instance>,                     │
│    WWrite: <func wrapping interpreted Write method>                 │
│  }                                                                   │
└─────────────────────────────────────────────────────────────────────┘
                              │
                              │ Pass to compiled code
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ Compiled Code (fmt.Fprint)                                          │
│                                                                      │
│  func Fprint(w io.Writer, ...) {                                    │
│    w.Write(data)  ◄── Calls _io_Writer.Write() method               │
│  }                                                                   │
└─────────────────────────────────────────────────────────────────────┘
                              │
                              │ Method delegation
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ Wrapper Method (compiled)                                           │
│                                                                      │
│  func (W _io_Writer) Write(p []byte) (int, error) {                 │
│    return W.WWrite(p)  ◄── Calls function field                     │
│  }                                                                   │
└─────────────────────────────────────────────────────────────────────┘
                              │
                              │ Function wrapper
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ genFunctionWrapper creates Go function that:                        │
│                                                                      │
│  1. Extracts receiver (*writer instance)                            │
│  2. Creates interpreter frame                                       │
│  3. Calls interpreted Write method's exec chain                     │
│  4. Converts return values back to Go values                        │
└─────────────────────────────────────────────────────────────────────┘
                              │
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ Interpreted Method Execution                                        │
│                                                                      │
│  func (w *writer) Write(p []byte) (int, error) {                    │
│    w.written = p       ◄── Actual interpreted code runs             │
│    return len(p), nil                                               │
│  }                                                                   │
└─────────────────────────────────────────────────────────────────────┘
```

### Step 1: Type Checking Phase
- Yaegi's type checker sees `w` has type `*writer`
- It needs to convert `*writer` to `io.Writer` interface
- Calls `genInterfaceWrapper(n, io.Writer.Type())`

### Step 2: Wrapper Creation
```go
func genInterfaceWrapper(n *node, typ reflect.Type) func(*frame) reflect.Value {
    // Get the pre-generated wrapper struct type for io.Writer
    // This returns the reflect.Type of _io_Writer from stdlib
    wrap := getWrapper(n, typ)
    
    // Find methods in the interpreted type
    methods[0], indexes[0] = n.typ.lookupMethod("Write")
    
    return func(f *frame) reflect.Value {
        v := value(f)  // Get the interpreted *writer value
        
        // Create wrapper instance
        w := reflect.New(wrap).Elem()  // New _io_Writer
        w.Field(0).Set(v)  // Set IValue to the concrete value
        
        // Bind the Write method to the WWrite field
        nod := *methods[0]
        nod.recv = &receiver{n, v, indexes[0]}
        w.Field(1).Set(genFunctionWrapper(&nod)(f))
        
        return w  // Return _io_Writer that implements io.Writer
    }
}
```

### Step 3: Runtime Execution
1. `fmt.Fprint` receives the `_io_Writer` wrapper struct
2. Go's runtime sees `_io_Writer` implements `io.Writer` (it has the `Write` method)
3. When `fmt.Fprint` calls `Write(p []byte)`, it calls the method on `_io_Writer`
4. That method delegates to `WWrite` (the function field)
5. `WWrite` is a wrapper created by `genFunctionWrapper()` that:
   - Extracts the receiver from the bound context
   - Calls the interpreted `Write` method  
   - Returns the result

The genius here: `_io_Writer.Write` is a real Go method compiled ahead of time, but it delegates to a function field that can be set at runtime!

### Step 4: Method Invocation
**Location**: `interp/run.go`, function `genFunctionWrapper()`

The function wrapper handles the interpreted→compiled boundary:
- Converts arguments from Go values to interpreter values
- Calls the interpreted function's exec chain
- Converts return values back to Go values

## Key Components

### getWrapper()
**Location**: `interp/use.go`

Returns the wrapper struct type for a given interface. This is pre-generated when the interpreter loads the stdlib symbols via `Use(stdlib.Symbols)`.

The wrappers are generated using the `yaegi extract` command, which processes Go packages and creates wrapper definitions for all interface types. For example:

```bash
yaegi extract io  # Generates stdlib/go1_21_io.go with _io_Writer, etc.
```

The extract tool creates:
1. The wrapper struct type definition (e.g., `_io_Writer`)
2. Methods on the wrapper that delegate to function fields
3. Registration in the Symbols map

### genValueInterface()
**Location**: `interp/value.go`

Wraps interpreted values in `valueInterface` when they're assigned to non-empty interfaces, preserving type information.

### lookupMethod()
**Location**: `interp/type.go`

Searches for methods in interpreted types, including:
- Direct methods on the type
- Methods from embedded fields
- Methods from embedded interfaces

### genFunctionWrapper()
**Location**: `interp/run.go`

Creates a Go function that bridges to interpreted function calls, handling:
- Receiver binding
- Argument conversion
- Return value conversion
- Frame management

## Why This Works

The genius of this approach:

1. **Separation of Concerns**: The wrapper struct handles interface satisfaction, while `valueInterface` preserves type info
2. **Lazy Evaluation**: Wrappers are created only when needed (at interface conversion time)
3. **Method Binding**: Pre-binding receivers means the wrapper methods have the correct signature
4. **Reflection-Based**: Uses Go's reflection to create types that satisfy interfaces dynamically

## Performance Considerations

- **Wrapper creation overhead**: Each interface conversion creates a new wrapper struct
- **Method call overhead**: Extra indirection through the wrapper
- **Memory overhead**: Wrapper structs hold function closures

## Limitations

1. Method values must have compatible signatures
2. Doesn't work with type assertions back to the original type (gets the wrapper instead)
3. Performance is slower than native interface calls

## Related Code Locations

- `interp/run.go`: Core wrapper generation (`genInterfaceWrapper`, `genFunctionWrapper`)
- `interp/value.go`: Value wrapping (`genValueInterface`, `valueInterface`)
- `interp/use.go`: Wrapper type registry (`getWrapper`)
- `interp/type.go`: Method lookup (`lookupMethod`, `lookupBinMethod`)
- `stdlib/`: Pre-generated interface wrapper definitions

## Testing

The test case in `_test/custom_writer.go` demonstrates this functionality:

```bash
cd /home/runner/work/yaegi/yaegi
go test -v ./interp -run TestFile/custom_writer.go
```

Additional related tests:
- `_test/issue-1166.go`: Custom type implementing io.Writer with type assertion
- `_test/issue-1185.go`: Interface slice with custom writer
- `_test/issue-1187.go`: Composed interfaces

## Conclusion

Yaegi's interface implementation uses a sophisticated wrapper pattern that:
1. Creates runtime-compatible struct types with method fields
2. Wraps interpreted values with type metadata
3. Binds methods to receivers at wrapper creation time
4. Bridges the interpreted-compiled boundary seamlessly

This allows interpreted code to work naturally with compiled code that expects interface implementations, making Yaegi a true Go interpreter rather than just an evaluator.

## Direct Answer to the Problem Statement

**Question**: "w is an instance of StructValue that is going to interpret a writer. but it is not implementing io.Writer itself, so how will the fmt.Fprint callback to execute the Write...."

**Answer**: 

The key insight is that Yaegi **doesn't** try to make the interpreted struct implement `io.Writer` directly. Instead:

1. **Pre-generated Wrappers**: Yaegi has pre-generated wrapper structs (like `_io_Writer`) that actually DO implement the interfaces at compile time.

2. **Runtime Population**: When converting an interpreted value to an interface, Yaegi creates an instance of the appropriate wrapper and populates its fields:
   - The concrete value goes in field 0
   - Function wrappers for each method go in the remaining fields

3. **Method Delegation**: The wrapper's compiled methods (like `_io_Writer.Write()`) simply delegate to their corresponding function fields, which are set to call the interpreted methods.

4. **Transparent to Caller**: From `fmt.Fprint`'s perspective, it receives a normal `io.Writer` implementation - it has no idea it's calling into interpreted code!

This is why the test case works: `w` doesn't implement `io.Writer`, but the `_io_Writer` wrapper does, and it knows how to delegate to `w`'s interpreted `Write` method.

The architecture elegantly solves the impedance mismatch between Go's static interface system and Yaegi's dynamic interpretation model.
