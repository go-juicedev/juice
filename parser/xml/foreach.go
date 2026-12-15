/*
Copyright 2023 eatmoreapple

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package xml

import (
	"fmt"
	"reflect"

	"github.com/go-juicedev/juice/driver"
	"github.com/go-juicedev/juice/eval"
	"github.com/go-juicedev/juice/internal/reflectlite"
	"github.com/go-juicedev/juice/node"
)

// ForeachNode represents a dynamic SQL fragment that iterates over a collection.
// It's commonly used for IN clauses, batch inserts, or any scenario requiring
// iteration over a collection of values in SQL generation.
//
// Fields:
//   - Collection: Expression to get the collection to iterate over
//   - Nodes: SQL fragments to be repeated for each item
//   - Item: Variable name for the current item in iteration
//   - Index: Variable name for the current index (optional)
//   - Open: String to prepend before the iteration results
//   - Close: String to append after the iteration results
//   - Separator: String to insert between iterations that produce SQL
//
// Example XML:
//
//	<foreach collection="list" item="item" index="i" open="(" separator="," close=")">
//	  #{item}
//	</foreach>
//
// Usage scenarios:
//
//  1. IN clauses:
//     WHERE ID IN (#{item})
//
//  2. Batch inserts:
//     INSERT INTO users VALUES
//     <foreach collection="users" item="user" separator=",">
//     (#{user.ID}, #{user.name})
//     </foreach>
//
//  3. Multiple conditions:
//     <foreach collection="ids" item="ID" separator="OR">
//     ID = #{ID}
//     </foreach>
//
// Example results:
//
//	Input collection: [1, 2, 3]
//	Configuration: open="(", separator=",", close=")"
//	Output: "(1,2,3)"
type ForeachNode struct {
	Collection string
	Nodes      []node.Node
	Item       string
	Index      string
	Open       string
	Close      string
	Separator  string
	BindNodes  bindNodeGroup
}

// Accept accepts parameters and returns query and arguments.
func (f ForeachNode) Accept(translator driver.Translator, p eval.Parameter) (query string, args []any, err error) {
	p = f.BindNodes.ConvertParameter(p)

	// if item already exists
	if _, exists := p.Get(f.Item); exists {
		return "", nil, fmt.Errorf("item %s already exists", f.Item)
	}

	// one collection from parameter
	value, exists := p.Get(f.Collection)
	if !exists {
		return "", nil, fmt.Errorf("collection %s not found", f.Collection)
	}

	// Unwrap interfaces before checking whether the value is iterable.
	if !value.CanInterface() {
		return "", nil, fmt.Errorf("collection %s can not be iterated", f.Collection)
	}

	for value.Kind() == reflect.Interface {
		value = value.Elem()
	}

	kind := value.Kind()
	if kind != reflect.Array && kind != reflect.Slice && kind != reflect.Map {
		return "", nil, fmt.Errorf("collection %s is not a slice or map", f.Collection)
	}
	length := value.Len()
	if length == 0 {
		return "", nil, nil
	}

	builder := getStringBuilder()
	defer putStringBuilder(builder)

	fp := eval.NewForeachParameter(p, f.Item, f.Index)
	args = make([]any, 0, length)
	prefix := f.Open
	renderItem := func() error {
		// Delay the prefix until the first child that produces SQL for this item.
		started := false
		for _, n := range f.Nodes {
			q, a, err := n.Accept(translator, fp)
			if err != nil {
				return err
			}
			if q == "" {
				continue
			}
			if !started {
				builder.WriteString(prefix)
				prefix = f.Separator
				started = true
			}
			builder.WriteString(q)
			args = append(args, a...)
		}
		fp.Clear()
		return nil
	}

	if kind == reflect.Map {
		iter := value.MapRange()
		for iter.Next() {
			fp.ItemValue = iter.Value()
			fp.IndexValue = iter.Key()
			if err := renderItem(); err != nil {
				return "", nil, err
			}
		}
	} else {
		for i := range length {
			fp.ItemValue = value.Index(i)
			if f.Index != "" {
				fp.IndexValue = reflectlite.FromInt(i)
			}
			if err := renderItem(); err != nil {
				return "", nil, err
			}
		}
	}

	if builder.Len() == 0 {
		return "", nil, nil
	}
	builder.WriteString(f.Close)
	return builder.String(), args, nil
}

var _ node.Node = (*ForeachNode)(nil)
